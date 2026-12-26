package mediaservers

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"slices"
	"sort"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An episode rule picks a show's episodes instead of the show. The show
// stays in the Library and keeps getting new episodes; the episodes it
// deletes stop being kept up to date, so they are not downloaded again.
// The show's own reasons to be left alone (Keep, a Download on its way, an
// ask not available yet, added today) hold for each of its episodes.

// RemoveEpisodesFunc deletes episodes of a show and keeps the show
// (library.Service.RemoveEpisodes); apply false only plans.
type RemoveEpisodesFunc func(ctx context.Context, titleID int64, sc library.RemoveScope, c library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error)

// maxKeepNewest bounds Keep the newest; a long-running show has a few
// thousand episodes at most.
const maxKeepNewest = 1000

// checkEpisodeRule refuses an episode rule that cannot be saved. Only the
// conditions that make sense for one episode are taken; Leaving soon on a
// media server and never adding again are for whole titles.
func checkEpisodeRule(r CleanupRule, watchOn bool) error {
	k := r.Conditions
	switch {
	case r.Kind != "show":
		return ruleError("a rule that applies to episodes is for shows")
	case k.LastWatchedDays != nil || k.AddedUnwatchedDays != nil || len(k.AskedBy) > 0 || k.InCollection != "":
		return ruleError("a rule that applies to episodes takes Finished by and Keep the newest only")
	case r.NeverAdd:
		return ruleError("never add again is for a rule that applies to whole titles")
	case r.PlexLabel:
		return ruleError("Leaving soon on media servers is for a rule that applies to whole titles")
	case k.FinishedBy == nil && k.KeepNewest == nil:
		return ruleError("a rule needs at least one condition")
	case k.KeepNewest != nil && (*k.KeepNewest < 1 || *k.KeepNewest > maxKeepNewest):
		return ruleError(fmt.Sprintf("keep the newest 1 to %d episodes", maxKeepNewest))
	case k.FinishedBy != nil && (k.FinishedBy.Days < 0 || k.FinishedBy.Days > 3650):
		return ruleError("days are 0 to 3650")
	case k.FinishedBy != nil && !watchOn:
		return ruleError("turn on watch history first: watch conditions need it")
	}
	return nil
}

// inScope says a rule looks at a title.
func inScope(r CleanupRule, t mediafiles.CleanupCandidate) bool {
	return t.Kind == r.Kind && (r.LibraryFolderID == nil || slices.Contains(t.Folders, *r.LibraryFolderID))
}

// episodeCount is how many episodes an episode rule looks at.
func (s *cleanupSnap) episodeCount(r CleanupRule) int {
	n := 0
	for _, t := range s.titles {
		if inScope(r, t) {
			n += len(s.episodes[t.ID])
		}
	}
	return n
}

// evaluateEpisodes lists the episodes an episode rule picks, show by show,
// each with the conditions met and, for those left alone, why.
func evaluateEpisodes(r CleanupRule, s *cleanupSnap, now time.Time) []CleanupMatch {
	out := []CleanupMatch{}
	k := r.Conditions
	for _, t := range s.titles {
		if !inScope(r, t) {
			continue
		}
		eps := slices.Clone(s.episodes[t.ID])
		sort.Slice(eps, func(i, j int) bool {
			if eps[i].Season != eps[j].Season {
				return eps[i].Season < eps[j].Season
			}
			return eps[i].Episode < eps[j].Episode
		})
		all := eps
		if k.KeepNewest != nil {
			eps = eps[:max(len(eps)-*k.KeepNewest, 0)]
		}
		skip := skipWhy(t, s, now)
		if skip == "" && s.handsOff {
			skip = "hands_off" // a delete would keep the files and only stop looking
		}
		var picked []mediafiles.CleanupEpisode
		for _, e := range eps {
			if k.FinishedBy != nil && (!s.watchOn || s.watchUnread || !finishedEpisode(k.FinishedBy, t, e, s, now)) {
				continue
			}
			picked = append(picked, e)
		}
		// Deleting an episode takes its copies in other folders too, so a rule
		// for one folder leaves it.
		elsewhere := func(e mediafiles.CleanupEpisode) bool {
			return r.LibraryFolderID != nil && slices.ContainsFunc(e.Folders, func(f int64) bool { return f != *r.LibraryFolderID })
		}
		// A file that also holds an episode that is left stays, so an
		// episode in it would lose its keep-up-to-date and keep its file.
		going := map[int64]bool{}
		for _, e := range picked {
			going[e.ItemID] = !elsewhere(e)
		}
		stays := map[int64]bool{}
		for _, e := range all {
			if !going[e.ItemID] {
				for _, f := range e.FileIDs {
					stays[f] = true
				}
			}
		}
		for _, e := range picked {
			var why []string
			if k.FinishedBy != nil {
				why = append(why, "finished_by")
			}
			if k.KeepNewest != nil {
				why = append(why, "keep_newest")
			}
			m := CleanupMatch{TitleID: t.ID, Kind: t.Kind, Name: t.Name, Year: t.Year, EpisodeID: e.ItemID, Season: e.Season, Episode: e.Episode,
				Bytes: e.Bytes, Why: why, Skip: skip}
			switch {
			case m.Skip != "":
			case e.TakenBack:
				m.Skip = "keep" // somebody restored it after a rule deleted it (#3010)
			case e.Protected:
				m.Skip = "protected"
			case e.Kept:
				m.Skip = "file_kept"
			case elsewhere(e):
				m.Skip = "other_folder"
			case e.Shared || slices.ContainsFunc(e.FileIDs, func(f int64) bool { return stays[f] }):
				m.Skip = "shared_file"
			}
			out = append(out, m)
		}
	}
	return out
}

// finishedEpisode is Finished by for one episode: every chosen person
// watched it at least Days ago, and so did someone of each who asked for
// the show, as for a whole title.
func finishedEpisode(f *FinishedBy, t mediafiles.CleanupCandidate, e mediafiles.CleanupEpisode, s *cleanupSnap, now time.Time) bool {
	chosen, ok := s.chosen(f)
	if !ok {
		return false
	}
	ct := cleanupTitle{id: t.ID, kind: t.Kind, name: t.Name, askers: s.askers[t.ID], eps: []seenKey{{t.ID, e.Season, e.Episode}}}
	return len(pickWatched([]cleanupTitle{ct}, s.seen, chosen, s.askerAccts, now.AddDate(0, 0, -f.Days))) == 1
}

// planEpisodes puts the delete plan a hand delete would show on the first
// episode of each show: one plan for the show's picked episodes together,
// since a file can hold more than one of them.
func (c *Cleanup) planEpisodes(ctx context.Context, matches []CleanupMatch) {
	if c.RemoveEpisodes == nil {
		return
	}
	first := map[int64]int{}
	ids := map[int64][]int64{}
	var order []int64
	for i, m := range matches {
		if _, ok := first[m.TitleID]; !ok {
			first[m.TitleID] = i
			order = append(order, m.TitleID)
		}
		ids[m.TitleID] = append(ids[m.TitleID], m.EpisodeID)
	}
	for n, title := range order {
		if n >= cleanupPreviewMax {
			return
		}
		p, err := c.RemoveEpisodes(ctx, title, library.RemoveScope{EpisodeIDs: ids[title]}, library.RemoveChoice{DeleteFiles: true}, false, domain.System)
		if err == nil {
			matches[first[title]].Plan = &p
		}
	}
}

// runEpisodes is a run's pass of the episode rules that are on: new picks
// are marked Leaving soon, marks that no longer match are dropped, and the
// episodes whose wait is over are deleted, within the run's limits.
func (c *Cleanup) runEpisodes(ctx context.Context, by domain.Actor, rules []CleanupRule, marks map[int64]episodeMark, snap *cleanupSnap, now time.Time, res *CleanupRunResult) error {
	byID := map[int64]CleanupRule{}
	want := map[int64]CleanupMatch{}
	ruleOf := map[int64]int64{}
	for _, r := range rules {
		byID[r.ID] = r
		if r.State != "on" || r.AppliesTo != "episodes" {
			continue
		}
		var picked []CleanupMatch
		for _, m := range evaluate(r, snap, now) {
			if m.Skip == "" {
				picked = append(picked, m)
			}
		}
		if n := snap.scopeCount(r); ruleTooWide(r, len(picked), n) {
			res.Stopped = append(res.Stopped, r.Name)
			c.event(ctx, by, domain.EventCleanupStopped, fmt.Sprintf("Clean-up rule %s picked %d of %d episodes and was held back", r.Name, len(picked), n),
				map[string]any{"rule_id": r.ID, "picked": len(picked), "episodes": n})
			continue
		}
		for _, m := range picked {
			if _, ok := want[m.EpisodeID]; !ok {
				want[m.EpisodeID], ruleOf[m.EpisodeID] = m, r.ID
			}
		}
	}
	// Hold episode marks whose watch history is stale until the server answers (#3011).
	held := map[int64]bool{}
	for id, m := range marks {
		r := byID[m.RuleID]
		if _, ok := want[id]; !ok && r.State == "on" && !slices.Contains(res.Stopped, r.Name) && usesWatch(r.Conditions) && snap.watchUnread {
			held[id] = true
		}
	}
	var newNames []string
	err := c.Store.Write(ctx, func(tx *sql.Tx) error {
		for id := range marks {
			if _, ok := want[id]; !ok && !held[id] {
				if err := dropEpisodeMark(tx, id); err != nil {
					return err
				}
				delete(marks, id)
				res.Unmarked++
			}
		}
		for id, m := range want {
			r := byID[ruleOf[id]]
			mk := episodeMark{ItemID: id, TitleID: m.TitleID, RuleID: r.ID, Why: m.Why, Bytes: m.Bytes, MarkedAt: now, LeavesAt: now.AddDate(0, 0, r.GraceDays)}
			if old, had := marks[id]; had {
				mk.MarkedAt, mk.LeavesAt = old.MarkedAt, stillLeaves(old.MarkedAt, old.LeavesAt, r.GraceDays)
			} else {
				res.Marked++
				newNames = append(newNames, fmt.Sprintf("%s S%02dE%02d", m.Name, m.Season, m.Episode))
			}
			if err := putEpisodeMark(tx, mk); err != nil {
				return err
			}
			marks[id] = mk
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(newNames) > 0 {
		sort.Strings(newNames)
		c.event(ctx, by, domain.EventCleanupMarked, fmt.Sprintf("%d episodes are leaving soon", len(newNames)), map[string]any{"episodes": newNames})
	}
	c.removeDueEpisodes(ctx, by, marks, held, byID, snap, now, res)
	return nil
}

// removeDueEpisodes deletes the marked episodes whose wait is over, a show's
// due episodes in one delete per rule folder, oldest waits first. Each delete
// counts as one title against the run's limit on titles, after the titles it
// deleted, and the episodes have the run's limit on size of their own.
func (c *Cleanup) removeDueEpisodes(ctx context.Context, by domain.Actor, marks map[int64]episodeMark, held map[int64]bool, rules map[int64]CleanupRule, snap *cleanupSnap, now time.Time, res *CleanupRunResult) {
	if c.RemoveEpisodes == nil {
		return
	}
	filesOf, mates := map[int64][]int64{}, map[int64][]int64{}
	foldersOf := map[int64][]int64{}
	for _, eps := range snap.episodes {
		for _, e := range eps {
			filesOf[e.ItemID] = e.FileIDs
			foldersOf[e.ItemID] = e.Folders
			for _, f := range e.FileIDs {
				mates[f] = append(mates[f], e.ItemID)
			}
		}
	}
	okFolder := c.foldersThere(ctx)
	type show struct {
		id    int64
		only  *int64 // the one Library folder its rule is for
		first time.Time
		ids   []int64
		bytes int64
	}
	shows := map[[2]int64]*show{}
	for _, m := range marks {
		if m.LeavesAt.After(now) || held[m.ItemID] || !okFolder(foldersOf[m.ItemID]) {
			continue // not due, held, or its Library folder is not mounted (#3009)
		}
		key, only := [2]int64{m.TitleID}, rules[m.RuleID].LibraryFolderID
		if only != nil {
			key[1] = *only
		}
		sh := shows[key]
		if sh == nil {
			sh = &show{id: m.TitleID, only: only, first: m.LeavesAt}
			shows[key] = sh
		}
		if m.LeavesAt.Before(sh.first) {
			sh.first = m.LeavesAt
		}
		sh.ids = append(sh.ids, m.ItemID)
		sh.bytes += m.Bytes
	}
	due := make([]*show, 0, len(shows))
	for _, sh := range shows {
		slices.Sort(sh.ids)
		if sh.ids = wholeFiles(sh.ids, filesOf, mates); len(sh.ids) > 0 {
			due = append(due, sh)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].first.Equal(due[j].first) {
			return due[i].first.Before(due[j].first)
		}
		return due[i].id < due[j].id
	})
	var bytes int64
	done := res.Removed
	for _, sh := range due {
		if done >= cleanupMaxTitles || ctx.Err() != nil {
			return // the rest goes on the next run
		}
		if bytes+sh.bytes > cleanupMaxBytes {
			// Take what fits now, the rest on the next run; a show too big for
			// one run never holds back the shows after it.
			var fit []int64
			var b int64
			for _, id := range sh.ids {
				if bytes+b+marks[id].Bytes <= cleanupMaxBytes {
					fit = append(fit, id)
					b += marks[id].Bytes
				}
			}
			if fit = wholeFiles(fit, filesOf, mates); len(fit) == 0 && bytes == 0 {
				fit = fileGroup(sh.ids, filesOf, mates) // one file bigger than a run's limit
			}
			if len(fit) == 0 {
				continue
			}
			b = 0
			for _, id := range fit {
				b += marks[id].Bytes
			}
			sh.ids, sh.bytes = fit, b
		}
		// Check the plan first: an episode whose files would stay (hands-off
		// or a look-only folder turned on since, a file protected since)
		// keeps its mark and its keep up to date.
		p, err := c.RemoveEpisodes(ctx, sh.id, library.RemoveScope{EpisodeIDs: sh.ids}, library.RemoveChoice{DeleteFiles: true, InSight: true}, false, by)
		if err != nil || p.Skipped {
			log.Printf("clean-up rules: episodes of title %d wait (protected or not planned): %v", sh.id, err)
			continue
		}
		// So does one with a file out of sight.
		for id, why := range p.Waits {
			log.Printf("clean-up rules: episode %d of title %d waits: %v", id, sh.id, why)
		}
		held := map[int64]bool{}
		for _, h := range p.Held {
			held[h.FileID] = true
		}
		sh.ids = slices.DeleteFunc(sh.ids, func(id int64) bool {
			return p.Waits[id] != nil || len(filesOf[id]) == 0 || slices.ContainsFunc(filesOf[id], func(f int64) bool { return !held[f] })
		})
		if sh.ids = wholeFiles(sh.ids, filesOf, mates); len(sh.ids) == 0 {
			continue
		}
		if _, err := c.RemoveEpisodes(ctx, sh.id, library.RemoveScope{EpisodeIDs: sh.ids}, library.RemoveChoice{DeleteFiles: true, OnlyFolder: sh.only, InSight: true}, true, by); err != nil {
			log.Printf("clean-up rules: episodes of title %d: %v", sh.id, err)
			continue
		}
		done++
		bytes += sh.bytes
		res.RemovedEpisodes += len(sh.ids)
		_ = c.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
			for _, id := range sh.ids {
				if err := dropEpisodeMark(tx, id); err != nil {
					return err
				}
			}
			return nil
		})
		for _, id := range sh.ids {
			delete(marks, id)
		}
	}
}

// wholeFiles keeps the episodes whose every file goes with all the episodes
// it holds: an episode whose file-mate is not going now waits for it, as a
// delete keeps a file that still holds an episode that stays.
func wholeFiles(ids []int64, filesOf, mates map[int64][]int64) []int64 {
	for {
		in := map[int64]bool{}
		for _, id := range ids {
			in[id] = true
		}
		kept := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
			return slices.ContainsFunc(filesOf[id], func(f int64) bool {
				return slices.ContainsFunc(mates[f], func(m int64) bool { return !in[m] })
			})
		})
		if len(kept) == len(ids) {
			return kept
		}
		ids = kept
	}
}

// fileGroup is the first episode of ids with every episode it shares a file
// with, so a file too big for one run still goes whole.
func fileGroup(ids []int64, filesOf, mates map[int64][]int64) []int64 {
	in := map[int64]bool{ids[0]: true}
	out := []int64{ids[0]}
	for i := 0; i < len(out); i++ {
		for _, f := range filesOf[out[i]] {
			for _, m := range mates[f] {
				if !in[m] && slices.Contains(ids, m) {
					in[m] = true
					out = append(out, m)
				}
			}
		}
	}
	return out
}
