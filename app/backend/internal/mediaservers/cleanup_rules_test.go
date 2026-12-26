package mediaservers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func intp(n int) *int { return &n }

// snapWorld is a snapshot with a few titles and people for the pure checks.
func snapWorld(now time.Time) *cleanupSnap {
	old, recent := now.AddDate(0, 0, -40), now.AddDate(0, 0, -5)
	ana, bo := watchAccount{1, "ana"}, watchAccount{1, "bo"}
	added := now.AddDate(0, 0, -100)
	s := &cleanupSnap{
		watchOn: true,
		titles: []mediafiles.CleanupCandidate{
			{ID: 1, Kind: "movie", Name: "Watched long ago", Bytes: 10, AddedAt: added, Folders: []int64{1}},
			{ID: 2, Kind: "movie", Name: "Watched lately", Bytes: 10, AddedAt: added, Folders: []int64{1}},
			{ID: 3, Kind: "movie", Name: "Never watched", Bytes: 10, AddedAt: added, Folders: []int64{2}},
			{ID: 4, Kind: "movie", Name: "Never watched, new", Bytes: 10, AddedAt: now.AddDate(0, 0, -3), Folders: []int64{1}},
			{ID: 5, Kind: "show", Name: "Show done", Bytes: 10, AddedAt: added, Folders: []int64{3}, Episodes: [][2]int{{1, 1}, {1, 2}}},
			{ID: 6, Kind: "show", Name: "Show half", Bytes: 10, AddedAt: added, Folders: []int64{3}, Episodes: [][2]int{{1, 1}, {1, 2}}},
			{ID: 7, Kind: "movie", Name: "Asked by 9", Bytes: 10, AddedAt: added, Folders: []int64{1}},
		},
		people: []watchAccount{ana, bo},
		seen: map[watchAccount]map[seenKey]time.Time{
			ana: {{title: 1}: old, {title: 2}: recent, {5, 1, 1}: old, {5, 1, 2}: old, {6, 1, 1}: old, {title: 7}: old},
			bo:  {{title: 1}: old, {5, 1, 1}: old, {5, 1, 2}: old, {title: 7}: old},
		},
		lastSeen:    map[int64]time.Time{},
		askers:      map[int64][]int64{7: {9}},
		askerAccts:  map[int64][]watchAccount{9: {bo}},
		openAsk:     map[int64]bool{},
		downloading: map[int64]bool{},
		folderCount: map[int64]int{1: 4, 2: 1, 3: 2},
	}
	for _, keys := range s.seen {
		for k, at := range keys {
			if at.After(s.lastSeen[k.title]) {
				s.lastSeen[k.title] = at
			}
		}
	}
	return s
}

func picked(r CleanupRule, s *cleanupSnap, now time.Time) []int64 {
	got := []int64{}
	for _, m := range evaluate(r, s, now) {
		got = append(got, m.TitleID)
	}
	return got
}

func TestCleanupConditions(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	folder := func(id int64) *int64 { return &id }
	for _, c := range []struct {
		name    string
		rule    CleanupRule
		watchOn bool
		want    []int64
	}{
		{"finished by everyone 30 days ago", CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 30}}}, true, []int64{1, 7}},
		{"finished by one chosen person", CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{People: []string{"1:ana"}, Days: 30}}}, true, []int64{1, 7}},
		{"finished too recently", CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{People: []string{"1:ana"}, Days: 1}}}, true, []int64{1, 2, 7}},
		{"show finished only with every episode", CleanupRule{Kind: "show", Conditions: CleanupConditions{FinishedBy: &FinishedBy{People: []string{"1:ana"}, Days: 30}}}, true, []int64{5}},
		{"show finished by everyone", CleanupRule{Kind: "show", Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 30}}}, true, []int64{5}},
		{"last watched 30 days ago", CleanupRule{Kind: "movie", Conditions: CleanupConditions{LastWatchedDays: intp(30)}}, true, []int64{1, 7}},
		{"last watched: no watch data never matches", CleanupRule{Kind: "movie", Conditions: CleanupConditions{LastWatchedDays: intp(0)}}, true, []int64{1, 2, 7}},
		{"added 30 days ago, never watched", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AddedUnwatchedDays: intp(30)}}, true, []int64{3}},
		{"added, never watched, any age", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AddedUnwatchedDays: intp(0)}}, true, []int64{3, 4}},
		{"asked by a person", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AskedBy: []int64{9}}}, true, []int64{7}},
		{"asked by somebody else", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AskedBy: []int64{8}}}, true, []int64{}},
		{"all conditions must hold", CleanupRule{Kind: "movie", Conditions: CleanupConditions{LastWatchedDays: intp(30), AskedBy: []int64{9}}}, true, []int64{7}},
		{"one Library folder only", CleanupRule{Kind: "movie", LibraryFolderID: folder(2), Conditions: CleanupConditions{AddedUnwatchedDays: intp(0)}}, true, []int64{3}},
		{"no condition picks nothing", CleanupRule{Kind: "movie"}, true, []int64{}},
		{"watch history off: finished never matches", CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 0}}}, false, []int64{}},
		{"watch history off: never watched is unknown", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AddedUnwatchedDays: intp(0)}}, false, []int64{}},
		{"watch history off: asked by still works", CleanupRule{Kind: "movie", Conditions: CleanupConditions{AskedBy: []int64{9}}}, false, []int64{7}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := snapWorld(now)
			s.watchOn = c.watchOn
			if got := picked(c.rule, s, now); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

// An asker who has not watched keeps a finished title off, as the watched
// clean-up list does.
func TestCleanupFinishedWaitsForAsker(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := snapWorld(now)
	s.askerAccts[9] = []watchAccount{{2, "nobody"}}
	if got := picked(CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 30}}}, s, now); !reflect.DeepEqual(got, []int64{1}) {
		t.Fatalf("got %v", got)
	}
}

func TestCleanupSkips(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rule := CleanupRule{Kind: "movie", Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 30}}}
	for _, c := range []struct {
		name string
		set  func(s *cleanupSnap)
		want string
	}{
		{"nothing in the way", func(*cleanupSnap) {}, ""},
		{"Keep mark", func(s *cleanupSnap) { s.titles[0].Keep = true }, "keep"},
		{"protected copy", func(s *cleanupSnap) { s.titles[0].Protected = true }, "protected"},
		{"still downloading", func(s *cleanupSnap) { s.downloading[1] = true }, "downloading"},
		{"ask not available yet", func(s *cleanupSnap) { s.openAsk[1] = true }, "asked_not_available"},
		{"added today", func(s *cleanupSnap) { s.titles[0].AddedAt = now.Add(-time.Hour) }, "added_today"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := snapWorld(now)
			c.set(s)
			ms := evaluate(rule, s, now)
			if len(ms) == 0 || ms[0].TitleID != 1 || ms[0].Skip != c.want {
				t.Fatalf("got %+v, want skip %q", ms, c.want)
			}
		})
	}
	t.Run("copy in another folder", func(t *testing.T) {
		folder := int64(1)
		s := snapWorld(now)
		s.titles[0].Folders = []int64{1, 2}
		r := CleanupRule{Kind: "movie", LibraryFolderID: &folder, Conditions: CleanupConditions{FinishedBy: &FinishedBy{Days: 30}}}
		ms := evaluate(r, s, now)
		if len(ms) == 0 || ms[0].TitleID != 1 || ms[0].Skip != "other_folder" {
			t.Fatalf("got %+v, want skip %q", ms, "other_folder")
		}
	})
}

func TestCheckRule(t *testing.T) {
	good := CleanupRule{Name: "Old movies", Kind: "movie", State: "preview", GraceDays: 14, Conditions: CleanupConditions{LastWatchedDays: intp(30)}}
	for _, c := range []struct {
		name    string
		edit    func(r *CleanupRule)
		watchOn bool
		ok      bool
	}{
		{"good", func(*CleanupRule) {}, true, true},
		{"no name", func(r *CleanupRule) { r.Name = " " }, true, false},
		{"music refused", func(r *CleanupRule) { r.Kind = "artist" }, true, false},
		{"no condition", func(r *CleanupRule) { r.Conditions = CleanupConditions{} }, true, false},
		{"wait too long", func(r *CleanupRule) { r.GraceDays = 400 }, true, false},
		{"bad state", func(r *CleanupRule) { r.State = "maybe" }, true, false},
		{"negative days", func(r *CleanupRule) { r.Conditions.LastWatchedDays = intp(-1) }, true, false},
		{"watch condition with history off", func(*CleanupRule) {}, false, false},
		{"asked by with history off", func(r *CleanupRule) { r.Conditions = CleanupConditions{AskedBy: []int64{2}} }, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := good
			c.edit(&r)
			if err := CheckRule(r, c.watchOn); (err == nil) != c.ok {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestTooWide(t *testing.T) {
	for _, c := range []struct {
		n, total int
		want     bool
	}{{0, 0, false}, {1, 4, false}, {1, 3, true}, {25, 100, false}, {26, 100, true}, {1, 0, true}} {
		if got := tooWide(c.n, c.total); got != c.want {
			t.Fatalf("%d of %d: got %v", c.n, c.total, got)
		}
	}
}

// removeCall is one call the fake Remove got.
type removeCall struct {
	id    int64
	c     library.RemoveChoice
	apply bool
}

// cleanupWorld is a Library with watch history on, the movie from
// mineWorld watched by ana, and filler movies so one pick is not a quarter.
func cleanupWorld(t *testing.T, fillers int) (*world, int64, *Cleanup, *[]removeCall) {
	t.Helper()
	w, movie, _ := mineWorld(t)
	withMovieFile(t, w, movie, 4096, false)
	seen(t, w, "Plex", "22", "ana", movie, 0, 0)
	for i := 0; i < fillers; i++ {
		addMovie(t, w, "Filler "+strconv.Itoa(i))
	}
	backdate(t, w)
	if err := os.MkdirAll(filepath.Join(w.lib, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.lib, "x", "x.mkv"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Hour)
	markWatchRead(t, w, now)
	var calls []removeCall
	c := &Cleanup{Store: w.s, Now: func() time.Time { return now },
		Remove: func(_ context.Context, id int64, ch library.RemoveChoice, apply bool, _ domain.Actor) (library.RemovePlan, error) {
			calls = append(calls, removeCall{id, ch, apply})
			if apply {
				err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
					_, err := tx.Exec("UPDATE titles SET state = 'removed' WHERE id = ?", id)
					return err
				})
				return library.RemovePlan{TitleID: id, Applied: true}, err
			}
			return library.RemovePlan{TitleID: id}, nil
		}}
	return w, movie, c, &calls
}

func markWatchRead(t *testing.T, w *world, at time.Time) {
	t.Helper()
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		ms, err := listServers(context.Background(), tx)
		if err != nil {
			return err
		}
		for _, m := range ms {
			if err := database.PutSetting(tx, watchGroup, watchReadKey+strconv.FormatInt(m.ID, 10), database.FormatTime(at), domain.System, at); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func addMovie(t *testing.T, w *world, name string) int64 {
	t.Helper()
	var id int64
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		ti := &mediafiles.Title{Kind: "movie", Name: name, SortName: strings.ToLower(name), MetadataSource: "local", Status: "released", SourceIDs: map[string]string{},
			GateDriver: "none", NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand", State: "active", Aliases: []string{}, MusicTypes: []string{}, Artwork: []string{}}
		if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
			return err
		}
		id = ti.ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	withMovieFile(t, w, id, 100, false)
	return id
}

// backdate makes every title older than a day, so none is "added today".
func backdate(t *testing.T, w *world) {
	t.Helper()
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET created_at = ?", database.FormatTime(time.Now().AddDate(0, 0, -10)))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func saveRule(t *testing.T, w *world, r CleanupRule) CleanupRule {
	t.Helper()
	if r.Name == "" {
		r.Name = "rule"
	}
	if r.Kind == "" {
		r.Kind = "movie"
	}
	if r.State == "" {
		r.State = "on"
	}
	if err := insertCleanupRule(context.Background(), w.s, &r, domain.System); err != nil {
		t.Fatal(err)
	}
	return r
}

func eventsOf(t *testing.T, w *world, kind string) int {
	t.Helper()
	_, n, err := w.s.Events(context.Background(), database.EventFilter{Kinds: []string{kind}})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCleanupRunMarksWaitsThenDeletes(t *testing.T) {
	w, movie, c, calls := cleanupWorld(t, 4)
	ctx := context.Background()
	saveRule(t, w, CleanupRule{GraceDays: 3, NeverAdd: true, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	res, err := c.Run(ctx, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if res.Marked != 1 || res.Removed != 0 || len(*calls) != 0 {
		t.Fatalf("first run: %+v, calls %v", res, *calls)
	}
	if eventsOf(t, w, domain.EventCleanupMarked) != 1 {
		t.Fatal("no Leaving soon alert")
	}
	marks, _ := listCleanupMarks(ctx, w.s.Read())
	if m := marks[movie]; m.LeavesAt.Sub(m.MarkedAt) != 72*time.Hour || !reflect.DeepEqual(m.Why, []string{"last_watched"}) {
		t.Fatalf("mark %+v", m)
	}
	// Again within the wait: nothing new, nothing deleted.
	if res, _ = c.Run(ctx, domain.System); res.Marked != 0 || res.Removed != 0 {
		t.Fatalf("second run: %+v", res)
	}
	later := time.Now().AddDate(0, 0, 4)
	markWatchRead(t, w, later)
	c.Now = func() time.Time { return later }
	if res, err = c.Run(ctx, domain.System); err != nil || res.Removed != 1 {
		t.Fatalf("after the wait: %+v %v", res, err)
	}
	if got := (*calls)[0]; got.id != movie || !got.apply || !got.c.DeleteFiles || !got.c.NeverAdd {
		t.Fatalf("remove call %+v", got)
	}
	if marks, _ = listCleanupMarks(ctx, w.s.Read()); len(marks) != 0 {
		t.Fatalf("marks left: %v", marks)
	}
}

// #3011: when a media server's last good watch-history read is too old,
// watch conditions pick nothing new and hold existing marks until it answers.
func TestCleanupStaleWatchHoldsAndSkips(t *testing.T) {
	w, movie, c, calls := cleanupWorld(t, 4)
	ctx := context.Background()
	rule := saveRule(t, w, CleanupRule{GraceDays: 3, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	now := c.now()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		return putCleanupMark(tx, cleanupMark{
			TitleID: movie, RuleID: rule.ID, Why: []string{"last_watched"},
			Bytes: 4096, MarkedAt: now.AddDate(0, 0, -4), LeavesAt: now.Add(-time.Hour),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// Last good read was 72 hours ago (past watchStale).
	markWatchRead(t, w, now.Add(-72*time.Hour))
	p, err := c.Preview(ctx, rule)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Unread || len(p.Matches) != 0 {
		t.Fatalf("stale preview: unread=%v matches=%+v, want unread=true and no matches", p.Unread, p.Matches)
	}
	res, err := c.Run(ctx, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 0 || res.Unmarked != 0 || len(*calls) != 0 {
		t.Fatalf("stale run: %+v calls=%v, want held mark with no delete", res, *calls)
	}
	if marks, err := listCleanupMarks(ctx, w.s.Read()); err != nil || len(marks) != 1 {
		t.Fatalf("marks = %v (%v), want mark kept", marks, err)
	}
	// Once the server answers again, the held mark proceeds.
	markWatchRead(t, w, now)
	res, err = c.Run(ctx, domain.System)
	if err != nil || res.Removed != 1 {
		t.Fatalf("fresh run: %+v %v", res, err)
	}
}

func TestCleanupGraceZeroDeletesOnFirstRun(t *testing.T) {
	w, _, c, calls := cleanupWorld(t, 4)
	saveRule(t, w, CleanupRule{GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.Marked != 1 || res.Removed != 1 || (*calls)[0].c.NeverAdd {
		t.Fatalf("%+v %v %v", res, err, *calls)
	}
}

func TestCleanupUnmarksOnKeepAndWhenNoLongerMatching(t *testing.T) {
	w, movie, c, calls := cleanupWorld(t, 4)
	ctx := context.Background()
	rule := saveRule(t, w, CleanupRule{GraceDays: 7, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, _ := c.Run(ctx, domain.System); res.Marked != 1 {
		t.Fatalf("not marked: %+v", res)
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.SetTitleKeep(ctx, tx, movie, true, domain.System) }); err != nil {
		t.Fatal(err)
	}
	if res, _ := c.Run(ctx, domain.System); res.Unmarked != 1 {
		t.Fatalf("Keep did not unmark: %+v", res)
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.SetTitleKeep(ctx, tx, movie, false, domain.System) }); err != nil {
		t.Fatal(err)
	}
	if res, _ := c.Run(ctx, domain.System); res.Marked != 1 {
		t.Fatalf("not marked again: %+v", res)
	}
	// The rule now wants a longer gap than the watch: no longer matching.
	rule.Conditions.LastWatchedDays = intp(30)
	if err := updateCleanupRule(ctx, w.s, &rule, domain.System); err != nil {
		t.Fatal(err)
	}
	if res, _ := c.Run(ctx, domain.System); res.Unmarked != 1 {
		t.Fatalf("not unmarked: %+v", res)
	}
	// A rule turned off drops its marks at once.
	rule.Conditions.LastWatchedDays = intp(0)
	_ = updateCleanupRule(ctx, w.s, &rule, domain.System)
	_, _ = c.Run(ctx, domain.System)
	rule.State = "off"
	_ = updateCleanupRule(ctx, w.s, &rule, domain.System)
	if marks, _ := listCleanupMarks(ctx, w.s.Read()); len(marks) != 0 {
		t.Fatalf("marks of an off rule: %v", marks)
	}
	if len(*calls) != 0 {
		t.Fatalf("deleted: %v", *calls)
	}
}

func TestCleanupTooWideStops(t *testing.T) {
	w, _, c, calls := cleanupWorld(t, 2) // 1 of 3 titles is over a quarter
	saveRule(t, w, CleanupRule{GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.Marked != 0 || len(res.Stopped) != 1 || len(*calls) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if eventsOf(t, w, domain.EventCleanupStopped) != 1 {
		t.Fatal("no alert for the stopped rule")
	}
}

func TestCleanupPreviewAndOffRulesDoNothing(t *testing.T) {
	w, _, c, calls := cleanupWorld(t, 4)
	saveRule(t, w, CleanupRule{State: "preview", GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	saveRule(t, w, CleanupRule{State: "off", GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.Marked != 0 || len(*calls) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// An upgrade adds the tables and no rules: a run reads nothing and changes
// nothing, and every title starts without a Keep mark.
func TestCleanupUpgradeWithNoRules(t *testing.T) {
	w, movie, c, calls := cleanupWorld(t, 0)
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.Marked != 0 || res.Removed != 0 || len(*calls) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if keep, err := mediafiles.TitleKeep(context.Background(), w.s.Read(), movie); err != nil || keep {
		t.Fatalf("keep %v %v", keep, err)
	}
	var kind string
	if err := w.s.Read().QueryRow("SELECT kind FROM schedules WHERE kind = 'cleanup_rules' AND every_seconds = 86400").Scan(&kind); err != nil {
		t.Fatalf("no daily run: %v", err)
	}
}

func TestCleanupPreviewEmptyLibrary(t *testing.T) {
	w := newWorld(t)
	watchOn(t, w, true)
	c := &Cleanup{Store: w.s}
	p, err := c.Preview(context.Background(), CleanupRule{Kind: "movie", Conditions: CleanupConditions{AddedUnwatchedDays: intp(0)}})
	if err != nil || len(p.Matches) != 0 || len(p.Skipped) != 0 || p.TooWide {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestCleanupPreviewShowsPlanAndSkips(t *testing.T) {
	w, movie, c, calls := cleanupWorld(t, 4)
	ctx := context.Background()
	other := addMovie(t, w, "Kept one")
	backdate(t, w)
	seen(t, w, "Plex", "22", "ana", other, 0, 0)
	_ = w.s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.SetTitleKeep(ctx, tx, other, true, domain.System) })
	p, err := c.Preview(ctx, CleanupRule{Kind: "movie", NeverAdd: true, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Matches) != 1 || p.Matches[0].TitleID != movie || p.Matches[0].Plan == nil || p.Bytes != 4096 {
		t.Fatalf("matches %+v", p.Matches)
	}
	if len(p.Skipped) != 1 || p.Skipped[0].Skip != "keep" {
		t.Fatalf("skipped %+v", p.Skipped)
	}
	if len(*calls) != 1 || (*calls)[0].apply || !(*calls)[0].c.NeverAdd {
		t.Fatalf("preview must only plan: %v", *calls)
	}
}

func TestCleanupRunLimits(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	w := newWorld(t)
	for _, c := range []struct {
		name  string
		marks int
		bytes int64
		want  int
	}{
		{"at most 50 titles", 60, 1, 50},
		{"at most 500 GB", 3, 200 << 30, 2},
		{"one title over the limit waits", 1, 600 << 30, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			removed := 0
			cl := &Cleanup{Store: w.s, Remove: func(context.Context, int64, library.RemoveChoice, bool, domain.Actor) (library.RemovePlan, error) {
				removed++
				return library.RemovePlan{}, nil
			}}
			marks := map[int64]cleanupMark{}
			for i := 0; i < c.marks; i++ {
				marks[int64(i+1000)] = cleanupMark{TitleID: int64(i + 1000), RuleID: 1, Bytes: c.bytes, LeavesAt: now.Add(-time.Hour)}
			}
			res := CleanupRunResult{}
			cl.removeDue(context.Background(), domain.System, marks, nil, map[int64]CleanupRule{}, &cleanupSnap{}, now, &res)
			if res.Removed != c.want || removed != c.want {
				t.Fatalf("removed %d (%d calls), want %d", res.Removed, removed, c.want)
			}
		})
	}
}

// #3009: when a share is unmounted, its Library folder can still exist as an
// empty directory. A clean-up run must leave due titles for the next run
// instead of removing them from the Library with nothing in Recently deleted.
func TestCleanupRunWaitsWhenFolderUnmounted(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 4)
	c.Remove = (&library.Service{Store: w.s}).Remove
	ctx := context.Background()
	rule := saveRule(t, w, CleanupRule{GraceDays: 3, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	now := c.now()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		return putCleanupMark(tx, cleanupMark{
			TitleID: movie, RuleID: rule.ID, Why: []string{"last_watched"},
			Bytes: 4096, MarkedAt: now.AddDate(0, 0, -4), LeavesAt: now.Add(-time.Hour),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// Empty mount point: directory exists, nothing inside it.
	if err := os.RemoveAll(filepath.Join(w.lib, "x")); err != nil {
		t.Fatal(err)
	}
	res, err := c.Run(ctx, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 0 {
		t.Fatalf("unmounted folder removed %d titles, want 0", res.Removed)
	}
	var state string
	if err := w.s.Read().QueryRow("SELECT state FROM titles WHERE id = ?", movie).Scan(&state); err != nil || state != "active" {
		t.Fatalf("title state = %q (%v), want active", state, err)
	}
	if marks, err := listCleanupMarks(ctx, w.s.Read()); err != nil || len(marks) != 1 {
		t.Fatalf("marks = %v (%v), want mark kept", marks, err)
	}
	// Once the share is mounted again with its file, the next run removes it.
	media := filepath.Join(w.lib, "x", "x.mkv")
	if err := os.MkdirAll(filepath.Dir(media), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(media, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = c.Run(ctx, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 1 {
		t.Fatalf("remounted folder removed %d titles, want 1", res.Removed)
	}
	if err := w.s.Read().QueryRow("SELECT state FROM titles WHERE id = ?", movie).Scan(&state); err != nil || state != "removed" {
		t.Fatalf("title state = %q (%v), want removed", state, err)
	}
	if marks, err := listCleanupMarks(ctx, w.s.Read()); err != nil || len(marks) != 0 {
		t.Fatalf("marks = %v (%v), want mark cleared", marks, err)
	}
}

// cleanupMux serves the clean-up routes as the person given.
func cleanupMux(w *world, c *Cleanup) func(who *webserver.Caller, method, path, body string) *httptest.ResponseRecorder {
	h := &Handlers{Store: w.s, Vault: w.v, Linker: &Linker{Store: w.s, Vault: w.v}, Cleanup: c}
	mux := http.NewServeMux()
	h.Routes(mux)
	return func(who *webserver.Caller, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if who != nil {
			r = r.WithContext(webserver.ContextWith(r.Context(), *who))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}
}

func TestCleanupRuleRoutes(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 4)
	do := cleanupMux(w, c)
	rec := do(nil, "POST", "/api/v1/library/cleanup-rules", `{"name":"Old movies","kind":"movie","state":"on","grace_days":7,"conditions":{"last_watched_days":0}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var made CleanupRule
	_ = json.Unmarshal(rec.Body.Bytes(), &made)
	if made.State != "preview" {
		t.Fatalf("a new rule starts in preview, got %q", made.State)
	}
	path := "/api/v1/library/cleanup-rules/" + strconv.FormatInt(made.ID, 10)
	on := `{"name":"Old movies","kind":"movie","state":"on","grace_days":7,"conditions":{"last_watched_days":0}}`
	if rec = do(nil, "PUT", path, on); rec.Code != http.StatusConflict {
		t.Fatalf("on without preview: %d", rec.Code)
	}
	if rec = do(nil, "GET", path+"/preview", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title_id":`+strconv.FormatInt(movie, 10)) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if rec = do(nil, "PUT", path, on); rec.Code != http.StatusOK {
		t.Fatalf("on after preview: %d %s", rec.Code, rec.Body)
	}
	// Changing what it picks needs a new preview.
	if rec = do(nil, "PUT", path, strings.Replace(on, `"last_watched_days":0`, `"last_watched_days":5`, 1)); rec.Code != http.StatusConflict {
		t.Fatalf("changed rule kept on: %d", rec.Code)
	}
	if rec = do(nil, "POST", "/api/v1/library/cleanup-rules", `{"name":"Music","kind":"artist","conditions":{"asked_by":[1]}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("music rule: %d", rec.Code)
	}
	if rec = do(nil, "POST", "/api/v1/library/cleanup-rules/preview", `{"kind":"movie","conditions":{"last_watched_days":0}}`); rec.Code != http.StatusOK {
		t.Fatalf("unsaved preview: %d %s", rec.Code, rec.Body)
	}
	if rec = do(nil, "GET", "/api/v1/library/cleanup-rules", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Old movies"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec = do(nil, "DELETE", path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec = do(nil, "DELETE", path, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete again: %d", rec.Code)
	}
}

// Rule routes and the Keep change are for the owner and admins; members
// get 403 from the permission check, and only read Leaving soon and Keep.
func TestCleanupRoutePermissions(t *testing.T) {
	member := webserver.Caller{Role: webserver.RoleMember}
	admin := webserver.Caller{Role: webserver.RoleAdmin}
	for route, want := range map[string]webserver.Perm{
		"GET /api/v1/library/cleanup-rules":              webserver.NeedUsers,
		"POST /api/v1/library/cleanup-rules":             webserver.NeedUsers,
		"PUT /api/v1/library/cleanup-rules/{id}":         webserver.NeedUsers,
		"DELETE /api/v1/library/cleanup-rules/{id}":      webserver.NeedUsers,
		"POST /api/v1/library/cleanup-rules/preview":     webserver.NeedUsers,
		"GET /api/v1/library/cleanup-rules/{id}/preview": webserver.NeedUsers,
		"PUT /api/v1/titles/{id}/keep":                   webserver.NeedUsers,
		"GET /api/v1/library/leaving-soon":               webserver.NeedSignedIn,
		"GET /api/v1/titles/{id}/keep":                   webserver.NeedSignedIn,
	} {
		got, ok := accounts.RoutePerms[route]
		if !ok || got != want {
			t.Fatalf("%s: %q", route, got)
		}
		if member.Has(got) != (want == webserver.NeedSignedIn) || !admin.Has(got) {
			t.Fatalf("%s: member or admin access wrong", route)
		}
	}
}

func TestLeavingSoonAndKeepRoutes(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 4)
	ctx := context.Background()
	_ = w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET rating = 'R' WHERE id = ?", movie)
		return err
	})
	saveRule(t, w, CleanupRule{GraceDays: 5, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, _ := c.Run(ctx, domain.System); res.Marked != 1 {
		t.Fatalf("not marked: %+v", res)
	}
	do := cleanupMux(w, c)
	adult := &webserver.Caller{UserID: 7, Role: webserver.RoleMember}
	kid := &webserver.Caller{UserID: 8, Role: webserver.RoleMember, MaxRating: "PG"}
	if rec := do(adult, "GET", "/api/v1/library/leaving-soon", ""); !strings.Contains(rec.Body.String(), `"name":"The Matrix"`) {
		t.Fatalf("member list: %s", rec.Body)
	}
	if rec := do(kid, "GET", "/api/v1/library/leaving-soon", ""); strings.Contains(rec.Body.String(), "The Matrix") {
		t.Fatalf("kid sees an R title: %s", rec.Body)
	}
	keepPath := "/api/v1/titles/" + strconv.FormatInt(movie, 10) + "/keep"
	if rec := do(kid, "GET", keepPath, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("kid keep: %d", rec.Code)
	}
	if rec := do(adult, "GET", keepPath, ""); !strings.Contains(rec.Body.String(), `"keep":false`) || strings.Contains(rec.Body.String(), `"leaves_at":null`) {
		t.Fatalf("keep: %s", rec.Body)
	}
	if rec := do(nil, "PUT", keepPath, `{"keep":true}`); rec.Code != http.StatusOK {
		t.Fatalf("set keep: %d %s", rec.Code, rec.Body)
	}
	if rec := do(adult, "GET", "/api/v1/library/leaving-soon", ""); strings.Contains(rec.Body.String(), "The Matrix") {
		t.Fatalf("kept title still leaving: %s", rec.Body)
	}
	if rec := do(nil, "PUT", "/api/v1/titles/999999/keep", `{"keep":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown title: %d", rec.Code)
	}
}

// The Plex label goes on a leaving title next to its other labels and
// comes off again, leaving the others.
func TestLeavingSoonPlexLabel(t *testing.T) {
	w, p, l, _ := labelWorld(t)
	ctx := context.Background()
	var movie int64
	_ = w.s.Read().QueryRow("SELECT id FROM titles WHERE name = 'The Matrix'").Scan(&movie)
	if err := l.LeavingSoonLabels(ctx, map[int64]bool{movie: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.state(); !reflect.DeepEqual(got["50"], []string{"Favs", "Leaving soon"}) {
		t.Fatalf("labels %v", got)
	}
	_, puts := p.state()
	if err := l.LeavingSoonLabels(ctx, map[int64]bool{movie: true}); err != nil {
		t.Fatal(err)
	}
	if _, again := p.state(); again != puts {
		t.Fatal("label put twice")
	}
	if err := l.LeavingSoonLabels(ctx, map[int64]bool{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.state(); !reflect.DeepEqual(got["50"], []string{"Favs"}) {
		t.Fatalf("labels after unmark %v", got)
	}
}

// The screen reads a rule's id as "id"; the row's bookkeeping stays out.
func TestCleanupRuleJSONHasID(t *testing.T) {
	var r CleanupRule
	r.ID, r.Name, r.Kind, r.State = 7, "x", "movie", "preview"
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != float64(7) || got["ID"] != nil || got["CreatedAt"] != nil {
		t.Fatalf("rule json = %s", b)
	}
}
