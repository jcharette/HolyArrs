package mediaservers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Clean-up rules pick movies and shows to leave the Library. A picked
// title first goes on the Leaving soon list for the rule's wait, then is
// deleted the way a hand delete is: its files go to the holding folder
// (Recently deleted), so a mistake can be undone. A rule never picks a
// title marked Keep, one with a protected copy, one still downloading, one
// somebody asked for that is not available yet, or one added today; and a
// watch condition never matches a title nobody has watch data for. A title
// already on the list stays there when a new file comes, and waits again.

// KindCleanupRules is the daily run of the clean-up rules.
const KindCleanupRules = "cleanup_rules"

// Limits of one run, so a wrong rule cannot empty the Library at once.
const (
	cleanupMaxTitles   = 50
	cleanupMaxBytes    = int64(500) << 30
	cleanupPreviewMax  = 200
	cleanupPreviewKeep = 24 * time.Hour
	// watchStale is how old a media server's last watch-history read may be
	// before clean-up rules stop trusting it. Watch history is read daily,
	// so 48 hours tolerates one missed read.
	watchStale = 48 * time.Hour
)

// ErrNeedsPreview says a rule can only be turned on after a fresh preview.
var ErrNeedsPreview = errors.New("preview the rule first: a rule turns on only within a day of its last preview")

// ruleError is a refusal of a rule as sent.
type ruleError string

func (e ruleError) Error() string { return string(e) }

// CleanupRule is one saved clean-up rule.
type CleanupRule struct {
	database.Meta
	Name            string            `db:"name" json:"name"`
	Kind            string            `db:"kind" json:"kind"`             // movie, show
	AppliesTo       string            `db:"applies_to" json:"applies_to"` // titles, episodes (a show's)
	LibraryFolderID *int64            `db:"library_folder_id" json:"library_folder_id"`
	Conditions      CleanupConditions `db:"conditions,json" json:"conditions"`
	GraceDays       int               `db:"grace_days" json:"grace_days"`
	NeverAdd        bool              `db:"never_add" json:"never_add"`
	PlexLabel       bool              `db:"plex_label" json:"plex_label"`
	State           string            `db:"state" json:"state"` // preview, on, off
	PreviewedAt     *time.Time        `db:"previewed_at" json:"previewed_at"`
}

// MarshalJSON sends the rule with its id as "id" and without the row's
// bookkeeping (the embedded Meta has no json names, so it came out as "ID").
func (r CleanupRule) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID              int64             `json:"id"`
		Name            string            `json:"name"`
		Kind            string            `json:"kind"`
		AppliesTo       string            `json:"applies_to"`
		LibraryFolderID *int64            `json:"library_folder_id"`
		Conditions      CleanupConditions `json:"conditions"`
		GraceDays       int               `json:"grace_days"`
		NeverAdd        bool              `json:"never_add"`
		PlexLabel       bool              `json:"plex_label"`
		State           string            `json:"state"`
		PreviewedAt     *time.Time        `json:"previewed_at"`
	}{r.ID, r.Name, r.Kind, r.AppliesTo, r.LibraryFolderID, r.Conditions, r.GraceDays, r.NeverAdd, r.PlexLabel, r.State, r.PreviewedAt})
}

// CleanupConditions are what a title must meet, all of them, to be picked.
// An unset condition is not checked; at least one must be set.
type CleanupConditions struct {
	// FinishedBy: every chosen person finished it at least Days ago.
	FinishedBy *FinishedBy `json:"finished_by,omitempty"`
	// LastWatchedDays: somebody watched it, last at least this many days ago.
	LastWatchedDays *int `json:"last_watched_days,omitempty"`
	// AddedUnwatchedDays: never watched, and its file (a show's first episode
	// file) arrived at least this many days ago; time spent waiting for a
	// file does not count.
	AddedUnwatchedDays *int `json:"added_unwatched_days,omitempty"`
	// AskedBy: one of these people asked for it.
	AskedBy []int64 `json:"asked_by,omitempty"`
	// InCollection: it is in a collection of this name on a media server.
	InCollection string `json:"in_collection,omitempty"`
	// KeepNewest (episode rules): the show's newest this many episodes with
	// a file stay; the ones before them may go.
	KeepNewest *int `json:"keep_newest,omitempty"`
}

// FinishedBy names the people who must have finished a title. No people
// means everyone the watch history knows.
type FinishedBy struct {
	People []string `json:"people"`
	Days   int      `json:"days"`
}

// CleanupMatch is one title a rule picks, with the conditions it met. Skip
// holds why the title is left alone although it meets them. An episode
// rule's match is one episode: EpisodeID, Season and Episode name it, and
// the title is its show.
type CleanupMatch struct {
	TitleID   int64               `json:"title_id"`
	Kind      string              `json:"kind"`
	Name      string              `json:"name"`
	Year      int                 `json:"year,omitempty"`
	EpisodeID int64               `json:"episode_id,omitempty"`
	Season    int                 `json:"season,omitempty"`
	Episode   int                 `json:"episode,omitempty"`
	Bytes     int64               `json:"bytes"`
	Why       []string            `json:"why"`
	Skip      string              `json:"skip,omitempty"`
	Plan      *library.RemovePlan `json:"plan,omitempty"`
}

// CleanupPreview is what a rule would pick today.
type CleanupPreview struct {
	Matches []CleanupMatch `json:"matches"`
	Skipped []CleanupMatch `json:"skipped"`
	Bytes   int64          `json:"bytes"`
	// FolderTitles is how many titles the rule looks at (episodes, for an
	// episode rule); TooWide is set when it picks more than a quarter of
	// them, which a run refuses.
	FolderTitles int  `json:"folder_titles"`
	TooWide      bool `json:"too_wide"`
	WatchHistory bool `json:"watch_history"`
	// Unread: a media server could not be read for the collection.
	Unread bool `json:"unread,omitempty"`
}

// CleanupRunResult is what one run did.
type CleanupRunResult struct {
	Marked   int `json:"marked"`
	Unmarked int `json:"unmarked"`
	Removed  int `json:"removed"`
	// RemovedEpisodes counts episodes deleted by episode rules; Marked and
	// Unmarked count episodes and titles alike.
	RemovedEpisodes int      `json:"removed_episodes"`
	Stopped         []string `json:"stopped"`
}

// RemoveFunc deletes a title from the Library (library.Service.Remove);
// apply false only plans.
type RemoveFunc func(ctx context.Context, titleID int64, c library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error)

// Cleanup runs the clean-up rules.
type Cleanup struct {
	Store  *database.Store
	Remove RemoveFunc
	// RemoveEpisodes deletes episodes of a show and keeps the show
	// (library.Service.RemoveEpisodes); apply false only plans.
	RemoveEpisodes RemoveEpisodesFunc
	// AskedBy lists, per title, who asked for it; OpenAsks the titles with
	// an ask not available yet (requests).
	AskedBy  func(ctx context.Context) (map[int64][]int64, error)
	OpenAsks func(ctx context.Context) (map[int64]bool, error)
	// Downloading lists the titles with a Download on its way (downloads).
	Downloading func(ctx context.Context) (map[int64]bool, error)
	Now         func() time.Time

	linker  atomic.Pointer[Linker]
	running sync.Mutex
}

// cleanupSnap is everything a rule is judged on, read once per run.
type cleanupSnap struct {
	watchOn bool
	// watchUnread: a media server's last good watch-history read is missing
	// or older than watchStale, so watch conditions pick nothing new and hold
	// existing marks until it answers again (#3011).
	watchUnread bool
	titles      []mediafiles.CleanupCandidate
	// episodes are each show's episodes with a file, read only for an
	// episode rule.
	episodes    map[int64][]mediafiles.CleanupEpisode
	people      []watchAccount
	seen        map[watchAccount]map[seenKey]time.Time
	lastSeen    map[int64]time.Time
	askers      map[int64][]int64
	askerAccts  map[int64][]watchAccount
	openAsk     map[int64]bool
	downloading map[int64]bool
	// handsOff: deletes keep files on disk (episode rules skip then).
	handsOff    bool
	folderCount map[int64]int
	// collected and unread are by collection name in lower case.
	collected map[string]map[int64]bool
	unread    map[string]bool
}

// SetLinker hands the media server links used to show Leaving soon.
func (c *Cleanup) SetLinker(l *Linker) { c.linker.Store(l) }

// Handle is the job handler of the daily run.
func (c *Cleanup) Handle(ctx context.Context, r *jobs.Run) error {
	res, err := c.Run(ctx, domain.Actor{Kind: "job"})
	if err != nil {
		return err
	}
	r.SetResult(map[string]any{"marked": res.Marked, "unmarked": res.Unmarked, "removed": res.Removed, "stopped": len(res.Stopped)})
	return nil
}

func (c *Cleanup) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// CheckRule refuses a rule that cannot be saved.
func CheckRule(r CleanupRule, watchOn bool) error {
	r.Name = strings.TrimSpace(r.Name)
	switch {
	case r.Name == "" || len([]rune(r.Name)) > 100:
		return ruleError("a rule needs a name of up to 100 characters")
	case r.Kind == "artist":
		return ruleError("music has no watch data yet, so clean-up rules are for movies and shows only")
	case r.Kind != "movie" && r.Kind != "show":
		return ruleError("a rule is for movies or shows")
	case r.GraceDays < 0 || r.GraceDays > 365:
		return ruleError("the wait is 0 to 365 days")
	case r.State != "preview" && r.State != "on" && r.State != "off":
		return ruleError("a rule is in preview, on or off")
	case r.AppliesTo != "" && r.AppliesTo != "titles" && r.AppliesTo != "episodes":
		return ruleError("a rule applies to whole titles or to episodes")
	}
	if r.AppliesTo == "episodes" {
		return checkEpisodeRule(r, watchOn)
	}
	k := r.Conditions
	if k.KeepNewest != nil {
		return ruleError("keep the newest episodes is for a rule that applies to episodes")
	}
	if k.FinishedBy == nil && k.LastWatchedDays == nil && k.AddedUnwatchedDays == nil && len(k.AskedBy) == 0 && k.InCollection == "" {
		return ruleError("a rule needs at least one condition")
	}
	for _, d := range []*int{k.LastWatchedDays, k.AddedUnwatchedDays} {
		if d != nil && (*d < 0 || *d > 3650) {
			return ruleError("days are 0 to 3650")
		}
	}
	if k.FinishedBy != nil && (k.FinishedBy.Days < 0 || k.FinishedBy.Days > 3650) {
		return ruleError("days are 0 to 3650")
	}
	switch {
	case len([]rune(k.InCollection)) > 100:
		return ruleError("a collection name has up to 100 characters")
	case strings.EqualFold(strings.TrimSpace(k.InCollection), leavingLabelText):
		return ruleError("Leaving soon is HolyArrs' own collection; name another one")
	}
	if usesWatch(k) && !watchOn {
		return ruleError("turn on watch history first: watch conditions need it")
	}
	return nil
}

// usesWatch says the conditions read the watch history.
func usesWatch(k CleanupConditions) bool {
	return k.FinishedBy != nil || k.LastWatchedDays != nil || k.AddedUnwatchedDays != nil
}

// Preview works out what a rule picks now. The first matches carry the
// delete plan a hand delete would show. Nothing changes.
func (c *Cleanup) Preview(ctx context.Context, r CleanupRule) (CleanupPreview, error) {
	snap, err := c.snapshot(ctx, r)
	if err != nil {
		return CleanupPreview{}, err
	}
	all := evaluate(r, snap, c.now())
	episodes := r.AppliesTo == "episodes"
	out := CleanupPreview{Matches: []CleanupMatch{}, Skipped: []CleanupMatch{}, FolderTitles: snap.scopeCount(r), WatchHistory: snap.watchOn, Unread: snap.unread[collectionKey(r.Conditions.InCollection)] || (usesWatch(r.Conditions) && snap.watchUnread)}
	for _, m := range all {
		if m.Skip != "" {
			out.Skipped = append(out.Skipped, m)
			continue
		}
		if !episodes && len(out.Matches) < cleanupPreviewMax && c.Remove != nil {
			p, err := c.Remove(ctx, m.TitleID, library.RemoveChoice{DeleteFiles: true, NeverAdd: r.NeverAdd}, false, domain.System)
			if err == nil {
				m.Plan = &p
			}
		}
		out.Bytes += m.Bytes
		out.Matches = append(out.Matches, m)
	}
	if episodes {
		c.planEpisodes(ctx, out.Matches)
	}
	out.TooWide = ruleTooWide(r, len(out.Matches), out.FolderTitles)
	return out, nil
}

// Run is one pass of every rule that is on: new picks are marked Leaving
// soon, marks that no longer match are dropped, and marks whose wait is
// over are deleted, within the run's limits.
func (c *Cleanup) Run(ctx context.Context, by domain.Actor) (CleanupRunResult, error) {
	c.running.Lock()
	defer c.running.Unlock()
	res := CleanupRunResult{Stopped: []string{}}
	rules, err := listCleanupRules(ctx, c.Store.Read())
	if err != nil {
		return res, err
	}
	marks, err := listCleanupMarks(ctx, c.Store.Read())
	if err != nil {
		return res, err
	}
	epMarks, err := listEpisodeMarks(ctx, c.Store.Read())
	if err != nil {
		return res, err
	}
	if len(marks) == 0 && len(epMarks) == 0 && !slices.ContainsFunc(rules, func(r CleanupRule) bool { return r.State == "on" }) {
		// Marks of the last rule are gone, but a server may still show them.
		if shown, err := leavingShown(ctx, c.Store.Read()); err != nil || !shown {
			return res, err // nothing to do: no media server calls
		}
	}
	var on []CleanupRule
	for _, r := range rules {
		if r.State == "on" {
			on = append(on, r)
		}
	}
	snap, err := c.snapshot(ctx, on...)
	if err != nil {
		return res, err
	}
	now := c.now()
	byID := map[int64]CleanupRule{}
	want := map[int64]CleanupMatch{}
	ruleOf := map[int64]int64{}
	for _, r := range rules {
		byID[r.ID] = r
		if r.State != "on" || r.AppliesTo == "episodes" {
			continue
		}
		var picked []CleanupMatch
		for _, m := range evaluate(r, snap, now) {
			// A listed title stays when a new file comes: people were shown its date.
			if _, listed := marks[m.TitleID]; m.Skip == "" || listed && m.Skip == "added_today" {
				picked = append(picked, m)
			}
		}
		if n := snap.scopeCount(r); tooWide(len(picked), n) {
			res.Stopped = append(res.Stopped, r.Name)
			c.event(ctx, by, domain.EventCleanupStopped, fmt.Sprintf("Clean-up rule %s picked %d of %d titles and was held back", r.Name, len(picked), n),
				map[string]any{"rule_id": r.ID, "picked": len(picked), "titles": n})
			continue
		}
		for _, m := range picked {
			if _, ok := want[m.TitleID]; !ok {
				want[m.TitleID], ruleOf[m.TitleID] = m, r.ID
			}
		}
	}
	// A mark whose collection or watch history could not be read is held: it
	// keeps its wait, and nothing is deleted for it until the server answers.
	held := map[int64]bool{}
	for id, m := range marks {
		r := byID[m.RuleID]
		if _, ok := want[id]; !ok && r.State == "on" && !slices.Contains(res.Stopped, r.Name) &&
			(snap.unread[collectionKey(r.Conditions.InCollection)] || (usesWatch(r.Conditions) && snap.watchUnread)) {
			held[id] = true
		}
	}
	var newNames []string
	err = c.Store.Write(ctx, func(tx *sql.Tx) error {
		for id := range marks {
			if _, ok := want[id]; !ok && !held[id] {
				if err := dropCleanupMark(tx, id); err != nil {
					return err
				}
				delete(marks, id)
				res.Unmarked++
			}
		}
		for id, m := range want {
			r := byID[ruleOf[id]]
			old, had := marks[id]
			mk := cleanupMark{TitleID: id, RuleID: r.ID, Why: m.Why, Bytes: m.Bytes, MarkedAt: now, LeavesAt: now.AddDate(0, 0, r.GraceDays)}
			if had {
				if m.Skip != "" { // a new file: the wait starts again, for a day at least
					old.MarkedAt, r.GraceDays = now, max(r.GraceDays, 1)
				}
				mk.MarkedAt, mk.LeavesAt = old.MarkedAt, stillLeaves(old.MarkedAt, old.LeavesAt, r.GraceDays)
			} else {
				res.Marked++
				newNames = append(newNames, m.Name)
			}
			if err := putCleanupMark(tx, mk); err != nil {
				return err
			}
			marks[id] = mk
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	if res.Marked > 0 {
		sort.Strings(newNames)
		c.event(ctx, by, domain.EventCleanupMarked, fmt.Sprintf("%d titles are leaving soon", res.Marked), map[string]any{"titles": newNames})
	}
	c.removeDue(ctx, by, marks, held, byID, snap, now, &res)
	c.label(ctx, marks, byID)
	if err := c.runEpisodes(ctx, by, rules, epMarks, snap, now, &res); err != nil {
		return res, err
	}
	return res, nil
}

// stillLeaves is when something already on Leaving soon goes, now that its
// rule waits graceDays: a longer wait (the rule was changed, or another rule
// picks it now) counts from the day it was marked and moves it later. A
// shorter one never moves it earlier: people were shown the first date, and
// it could already be past, so the title would go with no warning.
func stillLeaves(marked, leaves time.Time, graceDays int) time.Time {
	if at := marked.AddDate(0, 0, graceDays); at.After(leaves) {
		return at
	}
	return leaves
}

// foldersThere caches importer.FolderThere per Library folder, so a share
// that is not mounted is looked at and logged once instead of per title, and
// before a delete takes the file lock. The delete itself looks at each file
// (library.RemoveChoice.InSight).
func (c *Cleanup) foldersThere(ctx context.Context) func(folders []int64) bool {
	away := map[int64]bool{}
	return func(folders []int64) bool {
		return !slices.ContainsFunc(folders, func(id int64) bool {
			if _, done := away[id]; !done {
				var lf mediafiles.LibraryFolder
				err := database.Get(ctx, c.Store.Read(), "library_folders", id, &lf)
				if err == nil {
					err = importer.FolderThere(ctx, c.Store.Read(), lf)
				}
				if away[id] = err != nil; err != nil {
					log.Printf("clean-up rules: library folder %q waits: %v", lf.Label, err)
				}
			}
			return away[id]
		})
	}
}

// removeDue deletes the marked titles whose wait is over, oldest first,
// within the run's limits.
func (c *Cleanup) removeDue(ctx context.Context, by domain.Actor, marks map[int64]cleanupMark, held map[int64]bool, rules map[int64]CleanupRule, snap *cleanupSnap, now time.Time, res *CleanupRunResult) {
	if c.Remove == nil {
		return
	}
	foldersOf := map[int64][]int64{}
	for _, t := range snap.titles {
		foldersOf[t.ID] = t.Folders
	}
	okFolder := c.foldersThere(ctx)
	var due []cleanupMark
	for _, m := range marks {
		if !m.LeavesAt.After(now) && !held[m.TitleID] {
			due = append(due, m)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].LeavesAt.Equal(due[j].LeavesAt) {
			return due[i].LeavesAt.Before(due[j].LeavesAt)
		}
		return due[i].TitleID < due[j].TitleID
	})
	var bytes int64
	for _, m := range due {
		if res.Removed >= cleanupMaxTitles || bytes+m.Bytes > cleanupMaxBytes {
			return // the rest goes on the next run
		}
		if ctx.Err() != nil {
			return
		}
		if !okFolder(foldersOf[m.TitleID]) {
			continue // leave for the next run while its folder can't be trusted (#3009)
		}
		_, err := c.Remove(ctx, m.TitleID, library.RemoveChoice{DeleteFiles: true, NeverAdd: rules[m.RuleID].NeverAdd, OnlyFolder: rules[m.RuleID].LibraryFolderID, InSight: true}, true, by)
		if err != nil {
			log.Printf("clean-up rules: title %d: %v", m.TitleID, err)
			continue
		}
		bytes += m.Bytes
		res.Removed++
		_ = c.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return dropCleanupMark(tx, m.TitleID) })
		delete(marks, m.TitleID)
	}
}

// label shows the marked titles of rules that ask for it as leaving soon on
// the media servers, and unmarks the others. A server being away never
// blocks a run.
func (c *Cleanup) label(ctx context.Context, marks map[int64]cleanupMark, rules map[int64]CleanupRule) {
	l := c.linker.Load()
	if l == nil {
		return
	}
	want := map[int64]bool{}
	for id, m := range marks {
		if rules[m.RuleID].PlexLabel {
			want[id] = true
		}
	}
	if err := l.LeavingSoonLabels(ctx, want); err != nil {
		log.Printf("clean-up rules: Leaving soon on media servers: %v", err)
	}
}

func (c *Cleanup) event(ctx context.Context, by domain.Actor, kind, summary string, data map[string]any) {
	_ = c.Store.AddEvent(ctx, &domain.Event{Actor: by, Kind: kind, Summary: summary, Data: data, GroupKey: KindCleanupRules})
}

// snapshot reads what the rules judge, once.
func (c *Cleanup) snapshot(ctx context.Context, rules ...CleanupRule) (*cleanupSnap, error) {
	q := c.Store.Read()
	s := &cleanupSnap{watchOn: WatchHistoryOn(ctx, q), seen: map[watchAccount]map[seenKey]time.Time{}, lastSeen: map[int64]time.Time{},
		collected: map[string]map[int64]bool{}, unread: map[string]bool{},
		askers: map[int64][]int64{}, askerAccts: map[int64][]watchAccount{}, openAsk: map[int64]bool{}, downloading: map[int64]bool{}}
	var err error
	if s.titles, err = mediafiles.CleanupCandidates(ctx, q); err != nil {
		return nil, err
	}
	if s.folderCount, err = mediafiles.FolderTitleCounts(ctx, q); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(rules, func(r CleanupRule) bool { return r.AppliesTo == "episodes" }) {
		if s.episodes, err = mediafiles.CleanupEpisodes(ctx, q); err != nil {
			return nil, err
		}
		s.handsOff = parts.HandsOff(ctx, q)
	}
	if s.watchOn {
		s.watchUnread, err = watchHistoryStale(ctx, q, c.now())
		if err != nil {
			return nil, err
		}
		people, err := cleanupPeople(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			s.people = append(s.people, p.acc)
		}
		if s.seen, err = cleanupSeen(ctx, q); err != nil {
			return nil, err
		}
		for _, keys := range s.seen {
			for k, at := range keys {
				if at.After(s.lastSeen[k.title]) {
					s.lastSeen[k.title] = at
				}
			}
		}
	}
	if c.AskedBy != nil {
		if s.askers, err = c.AskedBy(ctx); err != nil {
			return nil, err
		}
		for _, us := range s.askers {
			for _, u := range us {
				if _, done := s.askerAccts[u]; done {
					continue
				}
				if s.askerAccts[u], err = accountsOf(ctx, q, u); err != nil {
					return nil, err
				}
			}
		}
	}
	if c.OpenAsks != nil {
		if s.openAsk, err = c.OpenAsks(ctx); err != nil {
			return nil, err
		}
	}
	if c.Downloading != nil {
		if s.downloading, err = c.Downloading(ctx); err != nil {
			return nil, err
		}
	}
	l := c.linker.Load()
	for _, r := range rules {
		key := collectionKey(r.Conditions.InCollection)
		if _, done := s.collected[key]; done || key == "" || l == nil {
			continue
		}
		if s.collected[key], err = l.CollectionTitles(ctx, r.Conditions.InCollection); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			log.Printf("clean-up rules: collection %q: %v", r.Conditions.InCollection, err)
			s.unread[key] = true
		}
	}
	return s, nil
}

func collectionKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// watchHistoryStale reports whether any configured media server lacks a
// watch-history read newer than watchStale.
func watchHistoryStale(ctx context.Context, q watchReader, now time.Time) (bool, error) {
	ms, err := listServers(ctx, q)
	if err != nil {
		return false, err
	}
	for _, m := range ms {
		raw := database.SettingOr(ctx, q, watchGroup, watchReadKey+strconv.FormatInt(m.ID, 10), "")
		at, err := time.Parse(database.TimeLayout, raw)
		if err != nil || now.Sub(at) > watchStale {
			return true, nil
		}
	}
	return false, nil
}

// scopeCount is how many titles a rule looks at.
func (s *cleanupSnap) scopeCount(r CleanupRule) int {
	if r.AppliesTo == "episodes" {
		return s.episodeCount(r)
	}
	if r.LibraryFolderID != nil {
		return s.folderCount[*r.LibraryFolderID]
	}
	n := 0
	for _, t := range s.titles {
		if t.Kind == r.Kind {
			n++
		}
	}
	return n
}

// tooWide says picking n of total titles is more than a quarter.
func tooWide(n, total int) bool { return n > 0 && n*4 > total }

// ruleTooWide is tooWide for a rule. Keep the newest leaves every show its
// newest episodes, so it cannot empty a show, and on a Library of long shows
// it picks most episodes by design; the run's limits still hold for it.
func ruleTooWide(r CleanupRule, n, total int) bool {
	if r.AppliesTo == "episodes" && r.Conditions.KeepNewest != nil {
		return false
	}
	return tooWide(n, total)
}

// evaluate lists the titles a rule picks, each with the conditions met and,
// for those left alone, why.
func evaluate(r CleanupRule, s *cleanupSnap, now time.Time) []CleanupMatch {
	if r.AppliesTo == "episodes" {
		return evaluateEpisodes(r, s, now)
	}
	out := []CleanupMatch{}
	for _, t := range s.titles {
		if t.Kind != r.Kind || (r.LibraryFolderID != nil && !slices.Contains(t.Folders, *r.LibraryFolderID)) {
			continue
		}
		why, ok := meets(r.Conditions, t, s, now)
		if !ok {
			continue
		}
		skip := skipWhy(t, s, now)
		if (skip == "" || skip == "added_today") && r.LibraryFolderID != nil && slices.ContainsFunc(t.Folders, func(f int64) bool { return f != *r.LibraryFolderID }) {
			skip = "other_folder" // deleting the title would take its copy in another folder too
		}
		out = append(out, CleanupMatch{TitleID: t.ID, Kind: t.Kind, Name: t.Name, Year: t.Year, Bytes: t.Bytes, Why: why, Skip: skip})
	}
	return out
}

// meets checks every set condition; unknown or stale watch data never matches.
func meets(k CleanupConditions, t mediafiles.CleanupCandidate, s *cleanupSnap, now time.Time) ([]string, bool) {
	var why []string
	if usesWatch(k) && (!s.watchOn || s.watchUnread) {
		return nil, false
	}
	if k.FinishedBy != nil {
		if !finishedByAll(k.FinishedBy, t, s, now) {
			return nil, false
		}
		why = append(why, "finished_by")
	}
	if k.LastWatchedDays != nil {
		last, ok := s.lastSeen[t.ID]
		if !ok || last.After(now.AddDate(0, 0, -*k.LastWatchedDays)) {
			return nil, false
		}
		why = append(why, "last_watched")
	}
	if k.AddedUnwatchedDays != nil {
		_, watched := s.lastSeen[t.ID]
		if watched || t.AddedAt.IsZero() || t.AddedAt.After(now.AddDate(0, 0, -*k.AddedUnwatchedDays)) {
			return nil, false
		}
		why = append(why, "added_unwatched")
	}
	if len(k.AskedBy) > 0 {
		if !slices.ContainsFunc(s.askers[t.ID], func(u int64) bool { return slices.Contains(k.AskedBy, u) }) {
			return nil, false
		}
		why = append(why, "asked_by")
	}
	if k.InCollection != "" {
		if !s.collected[collectionKey(k.InCollection)][t.ID] {
			return nil, false
		}
		why = append(why, "in_collection")
	}
	return why, len(why) > 0
}

// finishedByAll is the watched clean-up list's own test for one title:
// every chosen person finished it at least Days ago, and so did each asker.
func finishedByAll(f *FinishedBy, t mediafiles.CleanupCandidate, s *cleanupSnap, now time.Time) bool {
	chosen, ok := s.chosen(f)
	if !ok {
		return false
	}
	ct := cleanupTitle{id: t.ID, kind: t.Kind, name: t.Name, askers: s.askers[t.ID]}
	for _, e := range t.Episodes {
		ct.eps = append(ct.eps, seenKey{t.ID, e[0], e[1]})
	}
	return len(pickWatched([]cleanupTitle{ct}, s.seen, chosen, s.askerAccts, now.AddDate(0, 0, -f.Days))) == 1
}

// chosen are the watch accounts a Finished by condition names; no names
// means everyone the watch history knows. It is not ok when a chosen person
// is one the watch history no longer has (a server or account removed, or a
// shared Silo account whose plays moved to its profiles): they have finished
// nothing, and leaving them out would pick more.
func (s *cleanupSnap) chosen(f *FinishedBy) ([]watchAccount, bool) {
	if len(f.People) == 0 {
		return s.people, true
	}
	var out []watchAccount
	for _, a := range s.people {
		if slices.Contains(f.People, accountKey(a)) {
			out = append(out, a)
		}
	}
	return out, len(out) >= len(f.People)
}

// skipWhy is why a rule must leave a title alone, "" when it may pick it.
func skipWhy(t mediafiles.CleanupCandidate, s *cleanupSnap, now time.Time) string {
	switch {
	case t.Keep:
		return "keep"
	case t.Protected:
		return "protected"
	case s.downloading[t.ID]:
		return "downloading"
	case s.openAsk[t.ID]:
		return "asked_not_available"
	case t.AddedAt.IsZero() || t.AddedAt.After(now.Add(-24*time.Hour)):
		return "added_today"
	}
	return ""
}
