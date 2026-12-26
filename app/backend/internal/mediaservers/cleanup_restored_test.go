package mediaservers

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

var (
	ruleJob = domain.Actor{Kind: "job"}
	person  = domain.Actor{Kind: "user", ID: 1}
)

// restoreHeld puts everything of a title back from Recently deleted, or only
// the first n files, and says whether each was marked to stay.
func restoreHeld(t *testing.T, svc *library.Service, title int64, n int) (kept int) {
	t.Helper()
	held, err := svc.HeldFiles(context.Background(), title)
	if err != nil || len(held) == 0 {
		t.Fatalf("held %+v %v", held, err)
	}
	var ids []int64
	for _, h := range held {
		if n == 0 || len(ids) < n {
			ids = append(ids, h.ID)
		}
	}
	res, _, err := svc.RestoreHeld(context.Background(), ids, "", person)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Result != "restored" {
			t.Fatalf("restore %+v", res)
		}
		if r.Kept {
			kept++
		}
	}
	return kept
}

// A movie a rule deleted and a person took back stays, whatever the rule
// looked at, and does not look newly added. Without Keep the rules may pick it
// again (#3010).
func TestCleanupLeavesARestoredMovie(t *testing.T) {
	for _, c := range []struct {
		name string
		cond CleanupConditions
		hand bool
	}{
		{"never watched", CleanupConditions{AddedUnwatchedDays: intp(90)}, false},
		{"last watched", CleanupConditions{LastWatchedDays: intp(90)}, false},
		{"finished by", CleanupConditions{FinishedBy: &FinishedBy{Days: 90}}, false},
		{"asked by", CleanupConditions{AskedBy: []int64{9}}, false},
		{"deleted by hand", CleanupConditions{LastWatchedDays: intp(90)}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, movie, cl, _ := cleanupWorld(t, 8)
			ctx := context.Background()
			old := database.FormatTime(time.Now().AddDate(0, 0, -400))
			if err := os.MkdirAll(filepath.Join(w.lib, "m"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(w.lib, "m", "m.mkv"), []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
			execAll(t, w, "UPDATE files SET relative_path = 'm/m.mkv' WHERE id = (SELECT min(id) FROM files)",
				"UPDATE versions SET folder_name = 'm' WHERE id = (SELECT version_id FROM files WHERE relative_path = 'm/m.mkv')",
				"UPDATE titles SET created_at = '"+old+"' WHERE id = (SELECT title_id FROM versions WHERE folder_name = 'm')",
				"UPDATE titles SET keep = 1 WHERE name LIKE 'Filler%'", // only the movie is up for the rule
				"UPDATE watch_state SET last_watched_at = '"+old+"'")
			if c.cond.AddedUnwatchedDays != nil {
				execAll(t, w, "DELETE FROM watch_state")
			}
			at := time.Now()
			clock := func() time.Time { return at }
			svc := &library.Service{Store: w.s, Now: clock}
			cl.Remove, cl.Now = svc.Remove, clock
			if c.cond.AskedBy != nil {
				cl.AskedBy = func(context.Context) (map[int64][]int64, error) { return map[int64][]int64{movie: {9}}, nil }
			}
			title := func() mediafiles.Title {
				t.Helper()
				var ti mediafiles.Title
				if err := database.Get(ctx, w.s.Read(), "titles", movie, &ti); err != nil {
					t.Fatal(err)
				}
				return ti
			}
			run := func() string {
				t.Helper()
				if _, err := cl.Run(ctx, ruleJob); err != nil {
					t.Fatal(err)
				}
				return title().State
			}
			saveRule(t, w, CleanupRule{GraceDays: 0, Conditions: c.cond})
			added := title().CreatedAt
			if c.hand {
				if _, err := svc.Remove(ctx, movie, library.RemoveChoice{DeleteFiles: true}, true, person); err != nil {
					t.Fatal(err)
				}
			} else if run() != "removed" {
				t.Fatal("the rule did not delete it")
			}
			at = at.Add(time.Hour)
			if kept := restoreHeld(t, svc, movie, 0); (kept == 1) == c.hand {
				t.Fatalf("kept %d", kept)
			}
			if got := title().CreatedAt; !got.Equal(added) {
				t.Fatalf("it looks added on %v, was %v", got, added)
			}
			if c.hand {
				if keep, _ := mediafiles.TitleKeep(ctx, w.s.Read(), movie); keep {
					t.Fatal("a restore after a hand delete sets no Keep")
				}
				at = at.AddDate(0, 0, 2)
				if run() != "removed" {
					t.Fatal("the rule still looks at it")
				}
				return
			}
			for _, days := range []int{0, 2, 89, 91, 400} {
				at = at.AddDate(0, 0, days)
				if run() != "active" {
					t.Fatalf("deleted again after %d more days", days)
				}
			}
			execAll(t, w, "UPDATE titles SET keep = 0 WHERE name NOT LIKE 'Filler%'")
			if run() != "removed" {
				t.Fatal("without Keep the rule picks it again")
			}
		})
	}
}

// Episodes a rule deleted from a show that stayed: the one taken back stays,
// and the rule goes on for the show's other episodes.
func TestCleanupLeavesARestoredEpisode(t *testing.T) {
	w, ids, cl, _ := realEpisodes(t)
	at := time.Now()
	clock := func() time.Time { return at }
	svc := &library.Service{Store: w.s, Now: clock}
	cl.RemoveEpisodes, cl.Now = svc.RemoveEpisodes, clock
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	show := showOf(t, w, ids[0])
	present := func() (n int) {
		_ = w.s.Read().QueryRow("SELECT count(*) FROM files f JOIN versions v ON v.id = f.version_id WHERE v.title_id = ? AND f.state = 'present'", show).Scan(&n)
		return n
	}
	run := func() int {
		t.Helper()
		if _, err := cl.Run(context.Background(), ruleJob); err != nil {
			t.Fatal(err)
		}
		return present()
	}
	if n := run(); n != 2 {
		t.Fatalf("the rule left %d", n)
	}
	at = at.Add(time.Hour)
	if kept := restoreHeld(t, svc, show, 1); kept != 0 {
		t.Fatalf("says Kept for %d, but a rule for whole shows can still pick it", kept)
	}
	if keep, _ := mediafiles.TitleKeep(context.Background(), w.s.Read(), show); keep {
		t.Fatal("one episode must not keep the whole show")
	}
	for range 2 {
		at = at.AddDate(0, 0, 2)
		if n := run(); n != 3 {
			t.Fatalf("%d left, want the restored one and the newest two", n)
		}
	}
	// A tighter rule still takes the show's other episodes.
	execAll(t, w, "UPDATE cleanup_rules SET conditions = '{\"keep_newest\":1}'")
	if n := run(); n != 2 {
		t.Fatalf("%d left, want the restored one and the newest", n)
	}
	// A rule for whole shows does not look at single episodes: it still picks
	// the show, which is why the restore did not say Kept.
	cl.Remove = svc.Remove
	cl.AskedBy = func(context.Context) (map[int64][]int64, error) { return map[int64][]int64{show: {9}}, nil }
	pv, err := cl.Preview(context.Background(), CleanupRule{Name: "shows", Kind: "show", State: "on", Conditions: CleanupConditions{AskedBy: []int64{9}}})
	if err != nil || len(pv.Matches) != 1 || pv.Matches[0].TitleID != show {
		t.Fatalf("whole-show rule: %+v %v", pv, err)
	}
}

// A newer copy holds the episode's Slot when the deleted one is restored: the
// mark is about the restored file, so the newer copy gets neither it nor its words.
func TestRestoreBesideANewerCopyMarksNothing(t *testing.T) {
	w, ids, cl, dir := realEpisodes(t)
	ctx := context.Background()
	svc := &library.Service{Store: w.s}
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(3)}})
	if _, err := cl.Run(ctx, ruleJob); err != nil {
		t.Fatal(err)
	}
	if n := onDisk(t, dir); n != 3 {
		t.Fatalf("the rule left %d", n)
	}
	execAll(t, w, `INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, size, added_at, origin, placed_by)
		SELECT created_at, created_by, updated_at, updated_by, slot_ids, version_id, 's/newer.mkv', size, added_at, origin, placed_by FROM files WHERE state = 'gone'`,
		"UPDATE slots SET state = 'in_library', last_reason = 'imported', file_id = (SELECT id FROM files WHERE relative_path = 's/newer.mkv') WHERE file_id IS NULL AND item_id = "+strconv.FormatInt(ids[0], 10))
	restoreHeld(t, svc, showOf(t, w, ids[0]), 0)
	var why string
	if err := w.s.Read().QueryRow("SELECT last_reason FROM slots WHERE item_id = ? AND file_id = (SELECT id FROM files WHERE relative_path = 's/newer.mkv')", ids[0]).Scan(&why); err != nil || why != "imported" {
		t.Fatalf("the newer copy says %q %v", why, err)
	}
}

// Who deleted the title decides, not who put this one copy in Recently deleted:
// a copy that waited there already brings a movie a rule deleted back with Keep,
// and an episode a rule deleted stays without keeping a show a person deleted later.
func TestRestoreKeepsWhatHolyArrsDeleted(t *testing.T) {
	for _, c := range []struct {
		name  string
		title domain.Actor
		file  string
		kept  int
		keep  bool
		mark  bool
	}{
		{"an old copy of a title a rule deleted", ruleJob, `state = 'replaced', updated_by = '{"kind":"user","id":1}'`, 1, true, false},
		{"an episode a rule deleted, the show by hand", person, `state = 'gone', updated_by = '{"kind":"job"}'`, 0, false, true},
		{"all of it by hand", person, `state = 'gone'`, 0, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, ids, _, _ := realEpisodes(t)
			ctx := context.Background()
			svc := &library.Service{Store: w.s}
			show := showOf(t, w, ids[0])
			if _, err := svc.Remove(ctx, show, library.RemoveChoice{DeleteFiles: true}, true, c.title); err != nil {
				t.Fatal(err)
			}
			execAll(t, w, "UPDATE files SET "+c.file+" WHERE relative_path LIKE '.holyarrs-replaced/%'")
			if kept := restoreHeld(t, svc, show, 1); kept != c.kept {
				t.Fatalf("kept %d", kept)
			}
			if keep, err := mediafiles.TitleKeep(ctx, w.s.Read(), show); err != nil || keep != c.keep {
				t.Fatalf("keep %v %v, want %v", keep, err, c.keep)
			}
			eps, err := mediafiles.CleanupEpisodes(ctx, w.s.Read())
			if err != nil || len(eps[show]) != 1 || eps[show][0].TakenBack != c.mark {
				t.Fatalf("episodes %+v %v, want the mark %v", eps[show], err, c.mark)
			}
		})
	}
}

// A whole show gets Keep once; its episodes get no mark of their own, so
// turning Keep off lets every rule look at them again.
func TestRestoredShowGetsKeepOnly(t *testing.T) {
	w, ids, _, _ := realEpisodes(t)
	ctx := context.Background()
	svc := &library.Service{Store: w.s}
	show := showOf(t, w, ids[0])
	if _, err := svc.Remove(ctx, show, library.RemoveChoice{DeleteFiles: true}, true, ruleJob); err != nil {
		t.Fatal(err)
	}
	if kept := restoreHeld(t, svc, show, 0); kept != 4 {
		t.Fatalf("kept %d of 4", kept)
	}
	eps, err := mediafiles.CleanupEpisodes(ctx, w.s.Read())
	if err != nil || len(eps[show]) != 4 {
		t.Fatalf("episodes %+v %v", eps, err)
	}
	for _, e := range eps[show] {
		if e.TakenBack {
			t.Fatalf("marked on its own: %+v", e)
		}
	}
	if keep, _ := mediafiles.TitleKeep(ctx, w.s.Read(), show); !keep {
		t.Fatal("no Keep")
	}
}

func showOf(t *testing.T, w *world, episode int64) (show int64) {
	t.Helper()
	if err := w.s.Read().QueryRow("SELECT title_id FROM items WHERE id = ?", episode).Scan(&show); err != nil {
		t.Fatal(err)
	}
	return show
}
