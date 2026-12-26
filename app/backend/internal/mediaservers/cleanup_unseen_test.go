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

// #3009: a due title waits while a file of it is out of sight although its
// Library folder looks fine, and goes once the file is seen again or a rescan
// found it really gone.
func TestCleanupWaitsForUnseenFile(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		away  func(t *testing.T, w *world, movie int64) // what is out of sight
		back  func(t *testing.T, w *world, movie int64)
		first int // titles that go while it is out of sight
	}{
		{"all in sight", func(*testing.T, *world, int64) {}, nil, 1},
		{"something else in the empty mount point", func(t *testing.T, w *world, _ int64) {
			if err := os.RemoveAll(filepath.Join(w.lib, "x")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(w.lib, "readme.txt"), []byte("local"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, w *world, _ int64) {
			if err := os.MkdirAll(filepath.Join(w.lib, "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(w.lib, "x", "x.mkv"), []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, 0},
		{"a copy marked missing long ago", secondCopy(31), nil, 1},
		{"a copy marked missing last week", secondCopy(8), func(t *testing.T, w *world, _ int64) {
			execAll(t, w, "UPDATE files SET checked_at = '"+database.FormatTime(time.Now().AddDate(0, 0, -31))+"' WHERE state = 'missing'")
		}, 0},
		{"a copy marked missing long ago is back, no rescan yet", func(t *testing.T, w *world, movie int64) {
			secondCopy(31)(t, w, movie)
			if err := os.MkdirAll(filepath.Join(secondFolder(w), "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(secondFolder(w), "x", "x.mkv"), []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, w *world, _ int64) { execAll(t, w, "UPDATE files SET state = 'present'") }, 0},
		{"a trailer deleted by hand", func(t *testing.T, w *world, _ int64) {
			execAll(t, w, "CREATE TEMP TABLE tr_f AS SELECT * FROM files WHERE state = 'present' LIMIT 1",
				"UPDATE tr_f SET id = NULL, relative_path = 'x/x-trailer.mkv', origin = 'found', leftover_reason = 'extra', slot_ids = '[]', state = 'missing', checked_at = '"+database.FormatTime(time.Now())+"'", "INSERT INTO files SELECT * FROM tr_f")
		}, nil, 1},
		{"a link to a drive that is away", func(t *testing.T, w *world, _ int64) {
			if err := os.Remove(filepath.Join(w.lib, "x", "x.mkv")); err != nil {
				t.Fatal(err)
			}
			deadLink(t, w, w.lib)
		}, func(t *testing.T, w *world, _ int64) {
			if err := os.WriteFile(w.lib+"-drive.mkv", []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, 0},
		{"a copy marked missing long ago is a dead link", func(t *testing.T, w *world, movie int64) {
			secondCopy(31)(t, w, movie)
			deadLink(t, w, secondFolder(w))
		}, nil, 1},
		{"a copy marked missing long ago, its folder is not mounted now", func(t *testing.T, w *world, movie int64) {
			secondCopy(31)(t, w, movie)
			id := strconv.FormatInt(movie, 10)
			execAll(t, w, // another movie has a file in that folder
				"CREATE TEMP TABLE o_v AS SELECT * FROM versions ORDER BY id DESC LIMIT 1", "UPDATE o_v SET id = NULL, title_id = (SELECT max(id) FROM titles WHERE id != "+id+")", "INSERT INTO versions SELECT * FROM o_v",
				"CREATE TEMP TABLE o_f AS SELECT * FROM files WHERE state = 'present' LIMIT 1", "UPDATE o_f SET id = NULL, relative_path = 'o.mkv', version_id = (SELECT max(id) FROM versions)", "INSERT INTO files SELECT * FROM o_f")
		}, func(t *testing.T, w *world, _ int64) {
			if err := os.WriteFile(filepath.Join(secondFolder(w), "o.mkv"), []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, movie, c, _ := cleanupWorld(t, 4)
			c.Remove = (&library.Service{Store: w.s}).Remove
			saveRule(t, w, CleanupRule{GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
			tc.away(t, w, movie)
			if res, err := c.Run(ctx, domain.System); err != nil || res.Removed != tc.first {
				t.Fatalf("out of sight: %+v %v, want %d gone", res, err, tc.first)
			}
			if tc.back == nil {
				return
			}
			tc.back(t, w, movie)
			if res, err := c.Run(ctx, domain.System); err != nil || res.Removed != 1 {
				t.Fatalf("in sight again: %+v %v, want 1 gone", res, err)
			}
		})
	}
}

// deadLink puts a link to a file that is not there where a copy of the movie
// belongs.
func deadLink(t *testing.T, w *world, folder string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(folder, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.lib+"-drive.mkv", filepath.Join(folder, "x", "x.mkv")); err != nil {
		t.Skip("no links here:", err)
	}
}

func secondFolder(w *world) string { return w.lib + "-4k" }

// secondCopy gives the movie a 4K copy in a second, empty Library folder,
// marked missing by a rescan that many days ago.
func secondCopy(days int) func(*testing.T, *world, int64) {
	return func(t *testing.T, w *world, movie int64) { addSecondCopy(t, w, movie, days) }
}

func addSecondCopy(t *testing.T, w *world, movie int64, days int) {
	t.Helper()
	if err := os.MkdirAll(secondFolder(w), 0o755); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(movie, 10)
	execAll(t, w,
		"CREATE TEMP TABLE cp_lf AS SELECT * FROM library_folders LIMIT 1", "UPDATE cp_lf SET id = NULL, path = '"+filepath.ToSlash(secondFolder(w))+"'", "INSERT INTO library_folders SELECT * FROM cp_lf",
		"CREATE TEMP TABLE cp_v AS SELECT * FROM versions WHERE title_id = "+id+" LIMIT 1", "UPDATE cp_v SET id = NULL, is_main = 0, label = '4K', library_folder_id = (SELECT max(id) FROM library_folders)", "INSERT INTO versions SELECT * FROM cp_v",
		"CREATE TEMP TABLE cp_f AS SELECT * FROM files WHERE version_id IN (SELECT id FROM versions WHERE title_id = "+id+") LIMIT 1", "UPDATE cp_f SET id = NULL, state = 'missing', checked_at = '"+database.FormatTime(time.Now().AddDate(0, 0, -days))+"', version_id = (SELECT max(id) FROM versions)", "INSERT INTO files SELECT * FROM cp_f")
}

// An episode out of sight waits by itself: the others of its show still go.
func TestCleanupEpisodeUnseenFileWaits(t *testing.T) {
	w, _, c, dir := realEpisodes(t)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	hidden := filepath.Join(dir, "s", "S1E1.mkv") // the rule picks E1 and E2
	if err := os.Rename(hidden, hidden+".away"); err != nil {
		t.Fatal(err)
	}
	if runs := runDays(t, c); runs[1].RemovedEpisodes != 1 || runs[2].RemovedEpisodes != 0 {
		t.Fatalf("runs %+v, want E2 gone and E1 waiting", runs)
	}
	if err := os.Rename(hidden+".away", hidden); err != nil {
		t.Fatal(err)
	}
	if res, err := c.Run(context.Background(), domain.System); err != nil || res.RemovedEpisodes != 1 {
		t.Fatalf("back: %+v %v, want E1 gone", res, err)
	}
}

// So does an episode whose second copy a rescan marked missing this week.
func TestCleanupEpisodeMissingCopyWaits(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	e1 := strconv.FormatInt(ids[0], 10)
	execAll(t, w, "CREATE TEMP TABLE cp_f AS SELECT * FROM files WHERE id = (SELECT file_id FROM slots WHERE item_id = "+e1+")",
		"UPDATE cp_f SET id = NULL, relative_path = 's/4k.mkv', state = 'missing', checked_at = '"+database.FormatTime(time.Now())+"'", "INSERT INTO files SELECT * FROM cp_f")
	if runs := runDays(t, c); runs[1].RemovedEpisodes != 1 || onDisk(t, dir) != 3 {
		t.Fatalf("runs %+v, %d files left, want E2 gone and E1 waiting", runs, onDisk(t, dir))
	}
	execAll(t, w, "UPDATE files SET checked_at = '"+database.FormatTime(time.Now().AddDate(0, 0, -31))+"' WHERE state = 'missing'")
	if res, err := c.Run(context.Background(), domain.System); err != nil || res.RemovedEpisodes != 1 {
		t.Fatalf("a month later: %+v %v, want E1 gone", res, err)
	}
}

// The share drops after the run looked at its folder and before the delete.
func TestCleanupShareDropsBeforeDelete(t *testing.T) {
	w, _, c, _ := cleanupWorld(t, 4)
	remove := (&library.Service{Store: w.s}).Remove
	c.Remove = func(ctx context.Context, id int64, ch library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error) {
		if err := os.RemoveAll(filepath.Join(w.lib, "x")); err != nil {
			t.Fatal(err)
		}
		return remove(ctx, id, ch, apply, by)
	}
	saveRule(t, w, CleanupRule{GraceDays: 0, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, err := c.Run(context.Background(), domain.System); err != nil || res.Removed != 0 {
		t.Fatalf("%+v %v, want nothing gone", res, err)
	}
}
