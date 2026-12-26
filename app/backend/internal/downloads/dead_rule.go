package downloads

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// The faster rule for dead or crawling torrents, off by default: a torrent
// stuck on metadata for some minutes, or slower than some KB/s over some
// hours, fails and its Slots are searched again, before the stall rule would
// act.

// Setting keys of the dead or crawling torrent rule (group links). 0 is off.
const (
	SettingDeadMetadata = "dead_metadata_minutes"
	SettingCrawlKBps    = "crawl_kbps"
	SettingCrawlHours   = "crawl_hours"
)

const metadataTimeout = "stuck on metadata for "

// crawlMark is where a torrent stood when its speed window started.
type crawlMark struct {
	since time.Time
	done  int64
	// seen is when the rule last looked at the torrent.
	seen time.Time
}

func (st settings) deadOn() bool  { return st.deadMetadata > 0 || st.crawlOn() }
func (st settings) crawlOn() bool { return st.crawlKBps > 0 && st.crawlHours > 0 }

// deadRule fails every torrent the rule catches. The torrents are read from
// their Downloader by hash, never from a background list.
func (m *Manager) deadRule(ctx context.Context) {
	st := m.settings(ctx)
	if !st.deadOn() {
		m.keepCrawlMarks(nil)
		return
	}
	list, err := deadCandidates(ctx, m.Store.Read())
	if err != nil {
		return
	}
	live := map[int64]bool{}
	for did, dls := range byDownloader(list) {
		if ctx.Err() != nil {
			return
		}
		var dr domain.Downloader
		if database.Get(ctx, m.Store.Read(), "downloaders", did, &dr) != nil {
			continue
		}
		e, err := m.engine(ctx, dr)
		if err != nil {
			continue
		}
		jobs, err := readByHash(ctx, e, dr, dls)
		if err != nil {
			continue
		}
		for _, d := range dls {
			j, ok := jobs[strings.ToLower(d.ExternalID)]
			if !ok {
				continue
			}
			if keptByTag(j) {
				continue
			}
			live[d.ID] = true
			if d.StateReason != nil && *d.StateReason == StuckReason {
				// The whole Downloader stopped: its connection, not this torrent.
				// The speed window starts over once it moves again.
				m.dropCrawlMark(d.ID)
				continue
			}
			if reason := m.deadReason(st, d, j); reason != "" {
				m.failDead(ctx, dr, d, reason, st)
			}
		}
	}
	m.keepCrawlMarks(live)
}

// deadReason says why the rule fails d, or "" when it does not.
func (m *Manager) deadReason(st settings, d domain.Download, j Job) string {
	now := m.now()
	if stuckOnMetadata(j) {
		m.dropCrawlMark(d.ID)
		// From the last start or resume, as the stall timer: paused time never counts,
		// nor a break (sleep, a restart) the next read still has to take off.
		since := lastMoved(d)
		if st.deadMetadata > 0 && now.Sub(since) >= st.deadMetadata && !m.clockBehind(d.DownloaderID, now) {
			return metadataTimeout + hours(now.Sub(since))
		}
		return ""
	}
	if !st.crawlOn() || j.State != StateDownloading || j.Progress >= 1 || j.Size <= 0 {
		// Waiting or paused time never counts.
		m.dropCrawlMark(d.ID)
		return ""
	}
	done := int64(j.Progress * float64(j.Size))
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.crawl == nil {
		m.crawl = map[int64]crawlMark{}
	}
	mk, ok := m.crawl[d.ID]
	if !ok || done < mk.done {
		m.crawl[d.ID] = crawlMark{since: now, done: done, seen: now}
		return ""
	}
	if pause := m.crawlPause(mk.seen, now); pause.on() {
		mk.since = pause.shift(mk.since, now)
	}
	mk.seen = now
	m.crawl[d.ID] = mk
	took := now.Sub(mk.since)
	if took < st.crawlHours {
		return ""
	}
	if float64(done-mk.done)/took.Seconds() < st.crawlKBps*1024 {
		delete(m.crawl, d.ID)
		return fmt.Sprintf("slower than %s KB/s for %s", trimFloat(st.crawlKBps), hours(took))
	}
	m.crawl[d.ID] = crawlMark{since: now, done: done, seen: now}
	return ""
}

// crawlPause says what a speed window skips since the rule last looked at its
// torrent. A gap longer than three health checks means HolyArrs or the computer
// was away (sleep, a clock jump), which says nothing about the torrent's speed.
func (m *Manager) crawlPause(seen, now time.Time) stallPause {
	if !m.ClockGuard {
		return stallPause{}
	}
	span := now.Sub(seen)
	if span < 0 {
		// The clock went back: nothing between counts.
		return stallPause{grace: restartGrace, restart: true}
	}
	if span > 3*m.healthEvery() {
		return stallPause{span: span, grace: restartGrace}
	}
	return stallPause{}
}

// stuckOnMetadata reports a torrent that does not know its files yet.
func stuckOnMetadata(j Job) bool {
	switch j.Detail {
	case "metaDL", "forcedMetaDL", "metadata":
		return true
	}
	return j.State == StateDownloading && j.Size <= 0 && j.Progress == 0 && len(j.Files) == 0
}

// pauseSupersededTorrent keeps a retained torrent from waking up later and
// downloading a second copy. Only the Slot's previous Download can qualify,
// and only after its replacement is safely recorded.
func (m *Manager) pauseSupersededTorrent(ctx context.Context, dr domain.Downloader, previous *int64, next domain.Download) {
	if previous == nil || *previous == next.ID {
		return
	}
	if dr.Adapter != "qbittorrent" || readOnlyFor(dr) || dr.Removed || dr.State == "disabled" || next.Category == "" || next.ExternalID == "" ||
		next.ReleaseID == nil || len(next.SlotIDs) == 0 || next.PackFiles != nil {
		return
	}
	st := m.settings(ctx)
	if st.removeFailed || !st.removeStalled {
		return
	}
	db := m.Store.Read()
	var old domain.Download
	if database.Get(ctx, db, "downloads", *previous, &old) != nil || old.State != "failed" || old.StateReason == nil ||
		old.DownloaderID != dr.ID || old.Category != next.Category || old.ExternalID == "" || strings.EqualFold(old.ExternalID, next.ExternalID) ||
		old.ReleaseID == nil || *old.ReleaseID == *next.ReleaseID || !slices.ContainsFunc(next.SlotIDs, func(id int64) bool { return slices.Contains(old.SlotIDs, id) }) ||
		old.StartedAt == nil || old.Progress < 0 || old.Progress >= 1 || old.PackFiles != nil || old.CleanedAt != nil {
		return
	}
	stalled := strings.HasPrefix(*old.StateReason, StallPrefix)
	if !stalled && (st.deadMetadata <= 0 || !strings.HasPrefix(*old.StateReason, metadataTimeout)) {
		return
	}
	if !mayPauseRelease(ctx, db, *old.ReleaseID, stalled) || !slotsMovedOn(ctx, db, old) {
		return
	}
	// Metadata, a tag or a manual change in the client may have arrived
	// while the search ran. Leave the torrent alone on any uncertainty.
	gen := m.Generation(dr.ID)
	attempted := false
	err := m.ControlEngine(ctx, dr, func(e Engine) error {
		c, controls := e.(Controller)
		inspector, inspects := e.(TorrentInspector)
		if !controls || !inspects {
			return nil
		}
		// A successful add can return the hash before the torrent appears.
		// A torrent adopted by hash may belong to a different category.
		live, err := e.Get(ctx, next.ExternalID)
		for i := 1; errors.Is(err, ErrNotFound) && i < qbitConfirm.tries; i++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(qbitConfirm.every):
			}
			live, err = e.Get(ctx, next.ExternalID)
		}
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil || !strings.EqualFold(live.ID, next.ExternalID) || live.Category != next.Category ||
			!replacementReady(live) {
			return err
		}
		p, err := inspector.Properties(ctx, old.ExternalID)
		if err != nil || p.Private == nil || *p.Private || p.Speed != 0 || p.UpSpeed != 0 || p.DoneAt != nil || p.SeedingTime != 0 {
			return err
		}
		j, err := e.Get(ctx, old.ExternalID)
		if err != nil || sameJob(live, j.ID) || sameJob(live, j.AltID) || !stillStuck(old, j, p, stalled) {
			return err
		}
		// The replacement or the owner's permission can change during inspection.
		again, err := e.Get(ctx, next.ExternalID)
		if err != nil || !strings.EqualFold(again.ID, live.ID) || again.Category != next.Category ||
			!replacementReady(again) || sameJob(again, j.ID) || sameJob(again, j.AltID) {
			return err
		}
		now := m.settings(ctx)
		if now.removeFailed || !now.removeStalled || !stalled && now.deadMetadata <= 0 {
			return nil
		}
		var current domain.Downloader
		if database.Get(ctx, db, "downloaders", dr.ID, &current) != nil || readOnlyFor(current) || current.Removed || current.State == "disabled" ||
			current.URL != dr.URL || !exclusiveRetry(ctx, db, old.ID, next.ID, j) || m.Generation(dr.ID) != gen {
			return nil
		}
		attempted = true
		return c.PauseItem(ctx, old.ExternalID)
	})
	if !attempted {
		return
	}
	if err != nil {
		m.event(ctx, &old, "download_changed", "Could not pause the old torrent in "+dr.Name+": "+firstLine(err.Error()))
	} else {
		m.event(ctx, &old, "download_changed", "Paused the old torrent after confirming its replacement in "+dr.Name)
	}
}

// The general qBittorrent state mapper treats new state names as downloading.
// Only a known state is evidence for stopping a different torrent.
func replacementReady(j Job) bool {
	switch j.Detail {
	case "queuedDL", "checkingDL", "allocating", "checkingResumeData", "moving",
		"downloading", "stalledDL", "metaDL", "forcedDL", "forcedMetaDL":
		return j.State == StateQueued || j.State == StateDownloading
	}
	return j.State == StateFinished && j.Progress == 1
}

// slotsMovedOn says every Slot of the old Download now waits on another live
// Download. A season pack or album stays untouched until each of its episodes
// or tracks has its replacement, whether one new pack or one grab each.
func slotsMovedOn(ctx context.Context, db database.Querier, old domain.Download) bool {
	if len(old.SlotIDs) == 0 {
		return false
	}
	for _, id := range old.SlotIDs {
		did, ok := mediafiles.SlotActiveDownload(ctx, db, id)
		var d domain.Download
		if !ok || did == old.ID || database.Get(ctx, db, "downloads", did, &d) != nil ||
			!slices.Contains([]string{"sent", "queued", "downloading", "stalled", "paused", "finished"}, d.State) {
			return false
		}
	}
	return true
}

// A multi-episode file may have been selected for only one missing episode.
func multipleItems(r domain.Release) bool {
	switch releaseKind(r) {
	case releasename.KindMultiEpisode, releasename.KindAlbum:
		return true
	}
	return releaseIsPack(r)
}

// A fresh start, a changed file selection or any progress since the failure
// means the person or the swarm has taken over.
func stillStuck(old domain.Download, j Job, p TorrentDetail, stalled bool) bool {
	if !strings.EqualFold(j.ID, old.ExternalID) || j.Category != old.Category || len(j.Tags) != 0 ||
		j.AddedAt <= 0 || j.AddedAt > old.StartedAt.Unix() || j.State != StateDownloading || j.DoneAt != 0 || j.SeedingTime != 0 ||
		j.Speed != 0 || j.UpSpeed != 0 || j.Progress != old.Progress || j.LastActivity > old.UpdatedAt.Unix() ||
		j.SavePath != "" && old.SavePath != "" && j.SavePath != old.SavePath || j.customShareRule || len(j.Files) != len(old.FilesSeen) {
		return false
	}
	if l := j.Limits; l != nil && (l.Ratio != -2 || l.SeedingMinutes != -2 || l.InactiveMinutes != -2) {
		return false
	}
	// The normal no-progress timer can also expire before metadata arrives.
	if j.Detail == "metaDL" {
		return j.Progress == 0 && j.Size <= 0 && len(j.Files) == 0 && j.Uploaded == 0 && p.Size == 0 && p.Downloaded == 0 && p.Uploaded == 0
	}
	if !stalled || j.Detail != "stalledDL" || j.Size <= 0 || p.Size <= 0 || len(j.Files) == 0 {
		return false
	}
	// FilesSeen is captured when metadata first arrives. Its individual
	// percentages can be old, so compare progress on the Download above.
	for i, f := range j.Files {
		seen := old.FilesSeen[i]
		if f.Name != seen.Name || f.Size != seen.Size || f.Priority != seen.Priority {
			return false
		}
	}
	return true
}

// qBittorrent cannot know the private flag for certain until metadata
// arrives. Respect the Source's rules and skip known private sites as well.
func mayPauseRelease(ctx context.Context, db database.Querier, id int64, stalled bool) bool {
	var rel domain.Release
	var src domain.Source
	// A stall leaves the Release chosen so the person can resume it later.
	state := "turned_down"
	if stalled {
		state = "chosen"
	}
	if database.Get(ctx, db, "releases", id, &rel) != nil || rel.State != state || rel.Parsed["freeleech"] == true ||
		database.Get(ctx, db, "sources", rel.SourceID, &src) != nil || src.Limits.SeedGoal != nil || src.Limits.FreeleechOnly {
		return false
	}
	if src.Format == "site" {
		site, ok := sources.SiteByID(src.Extra["site"])
		return ok && !site.Private
	}
	return src.Format == "torznab"
}

func (m *Manager) dropCrawlMark(id int64) {
	m.mu.Lock()
	delete(m.crawl, id)
	m.mu.Unlock()
}

// keepCrawlMarks drops the marks of downloads not in live.
func (m *Manager) keepCrawlMarks(live map[int64]bool) {
	m.mu.Lock()
	for id := range m.crawl {
		if !live[id] {
			delete(m.crawl, id)
		}
	}
	m.mu.Unlock()
}
