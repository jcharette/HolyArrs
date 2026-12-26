package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// dropShare puts what is in dir out of reach, as when a share is not mounted,
// and leaves only the named files and folders (ending in /) in its place.
func dropShare(t *testing.T, dir string, leave ...string) (back func()) {
	t.Helper()
	share := filepath.Join(t.TempDir(), "share")
	if err := os.Rename(dir, share); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, l := range leave {
		if l[len(l)-1] == '/' {
			if err := os.MkdirAll(filepath.Join(dir, l), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		writeFile(t, filepath.Join(dir, l), "x")
	}
	return func() {
		t.Helper()
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(share, dir); err != nil {
			t.Fatal(err)
		}
	}
}

// A title stays while the share its other Version is on is away, whatever the
// mount point still shows and whatever the file is marked. It can go once
// another known file is seen in that folder.
func TestDiskCheckKeepsTitleWhateverTheMountPointShows(t *testing.T) {
	for _, c := range []struct {
		name    string
		leave   []string
		missing bool
	}{
		{"a stray file", []string{"NOT_MOUNTED"}, false},
		{"a stray file, marked missing", []string{"NOT_MOUNTED"}, true},
		{"a system folder", []string{"lost+found/"}, false},
		{"own folders, marked missing", []string{importer.HoldingDir + "/"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, lf, other, id := twoFolderWorld(t)
			ctx := context.Background()
			if err := os.RemoveAll(filepath.Join(lf.Path, "Dune")); err != nil {
				t.Fatal(err)
			}
			back := dropShare(t, other.Path, c.leave...)
			if c.missing {
				runSQL(t, s, "UPDATE files SET state = 'missing' WHERE relative_path LIKE '%2160p%'")
			}
			if r, err := svc.CheckDisk(ctx, lf.ID); err != nil || r.TitlesN != 0 {
				t.Fatalf("listed: %+v %v", r, err)
			}
			if res, err := svc.FixDisk(ctx, lf.ID, DiskFix{Remove: []int64{id}, Mounted: true}, domain.System); err != nil || res.Removed != 0 || titleState(t, s, id) == "removed" {
				t.Fatalf("removed: %+v %v", res, err)
			}
			back()
			if err := os.Remove(filepath.Join(other.Path, "Dune", "Dune 2160p.mkv")); err != nil {
				t.Fatal(err)
			}
			knownFileIn(t, s, other, "Heat/Heat 2160p.mkv")
			if res, err := svc.FixDisk(ctx, lf.ID, DiskFix{Remove: []int64{id}}, domain.System); err != nil || res.Removed != 1 {
				t.Fatalf("both copies gone: %+v %v", res, err)
			}
		})
	}
}

// knownFileIn puts a file of another movie, one the Library knows, in lf.
func knownFileIn(t *testing.T, s *database.Store, lf mediafiles.LibraryFolder, rel string) int64 {
	t.Helper()
	ctx := context.Background()
	other := dune
	other.IDs, other.Name, other.Year = map[string]string{"tmdb": "949"}, "Heat", 1995
	id, err := AddMovie(ctx, s, other, AddOptions{LibraryFolderID: lf.ID}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, s, lf, id, rel, "Heat", "imported")
	return id
}

// The checked folder with nothing but HolyArrs's own folders needs the
// owner's word too when its files were marked missing before.
func TestDiskCheckOwnFoldersOnlyMarkedMissing(t *testing.T) {
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	runSQL(t, s, "UPDATE files SET state = 'missing'")
	dropShare(t, lf.Path, importer.HoldingDir+"/")
	if r, err := svc.CheckDisk(ctx, lf.ID); err != nil || !r.Empty {
		t.Fatalf("report %+v %v", r, err)
	}
	if _, err := svc.FixDisk(ctx, lf.ID, DiskFix{Remove: []int64{id}}, domain.System); !errors.Is(err, ErrNotMounted) {
		t.Fatalf("unconfirmed: %v", err)
	}
}

// A rescan of the Library or of one title never marks a file missing, and so
// never looks for it again, only because the share dropped for a moment.
func TestRescanKeepsTheOnlyFileOfADroppedShare(t *testing.T) {
	for _, c := range []struct {
		name  string
		leave string
		other bool // another movie has a file in the folder too
		title bool // rescan only the title
	}{
		{"own folders, whole Library", importer.HoldingDir + "/", false, false},
		{"own folders, one title", importer.HoldingDir + "/", false, true},
		{"own folders, one title of two", importer.HoldingDir + "/", true, true},
		{"stray file, one title of two", "NOT_MOUNTED", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, lf, id := renameWorld(t)
			ctx := context.Background()
			rules := importer.DefaultFileRules()
			rules.LookAgainDeletedMovies = true
			if err := importer.SaveFileRules(ctx, s, rules, domain.System); err != nil {
				t.Fatal(err)
			}
			f := putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
			slot := slotsOf(t, s, id)[0].ID
			runSQL(t, s, "UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", f.ID, slot)
			if c.other {
				knownFileIn(t, s, lf, "Heat/Heat 1080p.mkv")
			}
			rescan := func() RescanResult {
				t.Helper()
				run := svc.Rescan
				if c.title {
					run = func(ctx context.Context, by domain.Actor) (RescanResult, error) { return svc.RescanTitle(ctx, id, by) }
				}
				r, err := run(ctx, domain.System)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			look := func() (state string, file sql.NullInt64) {
				t.Helper()
				if err := s.Read().QueryRow("SELECT state, file_id FROM slots WHERE id = ?", slot).Scan(&state, &file); err != nil {
					t.Fatal(err)
				}
				return state, file
			}
			back := dropShare(t, lf.Path, c.leave)
			r := rescan()
			if state, file := look(); r.Missing != 0 || r.Unreachable != 1 || state != "in_library" || !file.Valid {
				t.Fatalf("share away: %+v, slot %s, file kept %v", r, state, file.Valid)
			}
			// Back, and the file really deleted: noticed as before.
			back()
			if err := os.RemoveAll(filepath.Join(lf.Path, "Dune")); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(lf.Path, "notes.txt"), "x")
			r = rescan()
			if state, file := look(); r.Missing != 1 || state != "wanted" || file.Valid {
				t.Fatalf("deleted: %+v, slot %s, file kept %v", r, state, file.Valid)
			}
		})
	}
}

// A share that drops while a rescan is looking: the files it saw gone after
// that stay as they are, also when they are only a few of those it knows.
func TestRescanShareDropsWhileLooking(t *testing.T) {
	for _, c := range []struct {
		name           string
		title, returns bool // rescan only the title; the share is back before anything is written
	}{{"whole Library", false, false}, {"whole Library, back at once", false, true}, {"one title", true, false}, {"one title, back at once", true, true}} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, lf, id := renameWorld(t)
			ctx := context.Background()
			for _, n := range []string{"a", "b", "c", "d", "e"} {
				putFile(t, s, lf, id, "Dune/Dune "+n+".mkv", "Dune-"+n, "imported")
			}
			looks := 0
			var back func()
			svc.rescanPaused = func(stage string) {
				if stage != "looking" {
					return
				}
				looks++
				if looks == 5 { // four seen, the fifth is looked for on the bare mount point
					back = dropShare(t, lf.Path, "NOT_MOUNTED")
				}
			}
			if c.returns {
				// The last file is the one on the bare folder; put it back at
				// the point the rescan has seen everything.
				last := svc.rescanPaused
				svc.rescanPaused = func(stage string) {
					last(stage)
					if stage == "looked" && back != nil {
						back()
						back = nil
					}
				}
			}
			var r RescanResult
			var err error
			if c.title {
				r, err = svc.RescanTitle(ctx, id, domain.System)
			} else {
				r, err = svc.Rescan(ctx, domain.System)
			}
			if err != nil || r.Missing != 0 || looks != 5 {
				t.Fatalf("%+v %v after %d looks", r, err, looks)
			}
			var missing int
			if err := s.Read().QueryRow("SELECT count(*) FROM files WHERE state = 'missing'").Scan(&missing); err != nil || missing != 0 {
				t.Fatalf("%d files marked missing, %v", missing, err)
			}
			// Mounted, one file really deleted: noticed as before.
			if back != nil {
				back()
			}
			svc.rescanPaused = nil
			if err := os.Remove(filepath.Join(lf.Path, "Dune", "Dune e.mkv")); err != nil {
				t.Fatal(err)
			}
			if r, err = svc.RescanTitle(ctx, id, domain.System); err != nil || r.Missing != 1 {
				t.Fatalf("deleted: %+v %v", r, err)
			}
		})
	}
}

// Files marked missing earlier in a folder whose share is away: removing their
// titles needs the owner's word, as marking them did.
func TestDiskCheckRemoveAfterMarkedMissing(t *testing.T) {
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	knownFileIn(t, s, lf, "Heat/Heat 1080p.mkv")
	runSQL(t, s, "UPDATE files SET state = 'missing'")
	dropShare(t, lf.Path, "NOT_MOUNTED")
	r, err := svc.CheckDisk(ctx, lf.ID)
	if err != nil || r.TitlesN != 2 || !r.StillMostlyGone {
		t.Fatalf("report %+v %v", r, err)
	}
	fix := DiskFix{Remove: []int64{id}}
	if _, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); !errors.Is(err, ErrNotMounted) || titleState(t, s, id) == "removed" {
		t.Fatalf("unconfirmed: %v", err)
	}
	fix.Mounted = true
	if res, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); err != nil || res.Removed != 1 {
		t.Fatalf("confirmed: %+v %v", res, err)
	}
}

// A movie's only file renamed in its own folder shows the disk is there, even
// when the other movie's file really is gone.
func TestRescanTitleSeesItsOnlyFileRenamed(t *testing.T) {
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	runSQL(t, s, "UPDATE versions SET folder_name = 'Dune' WHERE title_id = ?", id)
	knownFileIn(t, s, lf, "Heat/Heat 1080p.mkv")
	if err := os.RemoveAll(filepath.Join(lf.Path, "Heat")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(lf.Path, "Dune", "Dune 1080p.mkv"), filepath.Join(lf.Path, "Dune", "Dune better.mkv")); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.RescanTitle(ctx, id, domain.System); err != nil || r.Missing != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}
