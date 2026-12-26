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
)

// twoFolders is a movie or show with one old file in Movies 4K, real folders
// and the Library's own delete. second gives it a copy in Movies.
func twoFolders(t *testing.T, kind string) (w *world, c *Cleanup, folder4K int64, second func(added time.Time), left func() int) {
	t.Helper()
	w, title, show := mineWorld(t)
	if kind == "show" {
		title = show
		seen(t, w, "Plex", "22", "ana", title, 1, 1)
	} else {
		seen(t, w, "Plex", "22", "ana", title, 0, 0)
	}
	dirs := []string{filepath.ToSlash(t.TempDir()), filepath.ToSlash(t.TempDir())}
	var hd int64
	_ = w.s.Read().QueryRow("SELECT id FROM library_folders LIMIT 1").Scan(&hd)
	copyRow := []string{"CREATE TEMP TABLE lf AS SELECT * FROM library_folders WHERE id = " + strconv.FormatInt(hd, 10),
		"UPDATE temp.lf SET id = NULL, path = '" + dirs[1] + "'", "INSERT INTO library_folders SELECT * FROM temp.lf", "DROP TABLE temp.lf",
		"UPDATE library_folders SET path = '" + dirs[0] + "' WHERE id = " + strconv.FormatInt(hd, 10)}
	execAll(t, w, copyRow...)
	_ = w.s.Read().QueryRow("SELECT max(id) FROM library_folders").Scan(&folder4K)
	rel := "t" + strconv.FormatInt(title, 10) + "/copy.mkv"
	add := func(dir string, lf int64, added time.Time) {
		withMovieFile(t, w, title, 4096, false)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		execAll(t, w, "UPDATE versions SET library_folder_id = "+strconv.FormatInt(lf, 10)+" WHERE id = (SELECT max(id) FROM versions)",
			"UPDATE files SET relative_path = '"+rel+"', added_at = '"+database.FormatTime(added.UTC())+"' WHERE id = (SELECT max(id) FROM files)")
	}
	for i := 0; i < 8; i++ { // so one pick is not a quarter
		id := strconv.FormatInt(addMovie(t, w, "Filler "+strconv.Itoa(i)), 10)
		execAll(t, w, "UPDATE titles SET kind = '"+kind+"' WHERE id = "+id, "UPDATE versions SET library_folder_id = "+strconv.FormatInt(folder4K, 10)+" WHERE title_id = "+id)
	}
	backdate(t, w)
	add(dirs[1], folder4K, time.Now().AddDate(0, 0, -10))
	execAll(t, w, "UPDATE versions SET label = '4K' WHERE title_id = "+strconv.FormatInt(title, 10))
	left = func() int {
		n := 0
		for _, d := range dirs {
			if _, err := os.Stat(filepath.Join(d, rel)); err == nil {
				n++
			}
		}
		return n
	}
	return w, &Cleanup{Store: w.s, Remove: (&library.Service{Store: w.s}).Remove}, folder4K, func(added time.Time) { add(dirs[0], hd, added) }, left
}

// A rule for one folder keeps a title that is in two; one for every folder
// takes both copies.
func TestCleanupFolderRuleKeepsOtherCopy(t *testing.T) {
	for _, kind := range []string{"movie", "show"} {
		for _, every := range []bool{false, true} {
			t.Run(kind+" every folder "+strconv.FormatBool(every), func(t *testing.T) {
				w, c, lf, second, left := twoFolders(t, kind)
				second(time.Now().AddDate(0, 0, -10))
				r, want := CleanupRule{Kind: kind, LibraryFolderID: &lf, GraceDays: 3, Conditions: CleanupConditions{LastWatchedDays: intp(0)}}, 2
				if every {
					r.LibraryFolderID, want = nil, 0
				}
				saveRule(t, w, r)
				if runs := runDays(t, c); len(runs[0].Stopped) != 0 || left() != want {
					t.Fatalf("runs %+v, %d copies left, want %d", runs, left(), want)
				}
			})
		}
	}
}

// A title on Leaving soon comes off on the first run after its second copy
// came, instead of getting a new date it will not leave on.
func TestCleanupSecondCopyTakesTitleOffTheList(t *testing.T) {
	w, c, lf, second, left := twoFolders(t, "movie")
	saveRule(t, w, CleanupRule{LibraryFolderID: &lf, GraceDays: 7, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, err := c.Run(context.Background(), domain.System); err != nil || res.Marked != 1 {
		t.Fatalf("first run %+v %v", res, err)
	}
	second(time.Now())
	if res, err := c.Run(context.Background(), domain.System); err != nil || res.Unmarked != 1 || left() != 2 {
		t.Fatalf("second run %+v %v, %d copies left", res, err, left())
	}
}

// A copy that comes in another folder after the run read the Library, while
// the delete waits for that import: nothing is deleted.
func TestCleanupCopyComesDuringTheRun(t *testing.T) {
	t.Run("title", func(t *testing.T) {
		w, c, lf, second, left := twoFolders(t, "movie")
		saveRule(t, w, CleanupRule{LibraryFolderID: &lf, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
		remove := c.Remove
		c.Remove = func(ctx context.Context, id int64, ch library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error) {
			second(time.Now())
			return remove(ctx, id, ch, apply, by)
		}
		if res, err := c.Run(context.Background(), domain.System); err != nil || res.Marked != 1 || res.Removed != 0 || left() != 2 {
			t.Fatalf("%+v %v, %d copies left", res, err, left())
		}
	})
	t.Run("episodes", func(t *testing.T) {
		w, ids, c, dir := realEpisodes(t)
		var lf int64
		_ = w.s.Read().QueryRow("SELECT id FROM library_folders LIMIT 1").Scan(&lf)
		other := t.TempDir()
		if err := os.MkdirAll(filepath.Join(other, "s"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, "s", "S1E1.mkv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		remove, came := c.RemoveEpisodes, false
		c.RemoveEpisodes = func(ctx context.Context, id int64, sc library.RemoveScope, ch library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error) {
			if apply && !came {
				came = true
				copyEpisode(t, w, ids[0], lf, filepath.ToSlash(other))
			}
			return remove(ctx, id, sc, ch, apply, by)
		}
		saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", LibraryFolderID: &lf, GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
		runs := runDays(t, c)
		// The run it came in deletes nothing; the next one takes only the
		// episode that has no other copy.
		if !came || runs[1].RemovedEpisodes != 0 || runs[2].RemovedEpisodes != 1 || onDisk(t, dir) != 3 || onDisk(t, other) != 1 {
			t.Fatalf("runs %+v, %d and %d files left", runs, onDisk(t, dir), onDisk(t, other))
		}
	})
}
