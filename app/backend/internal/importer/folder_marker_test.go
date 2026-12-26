package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func folderAt(t *testing.T, s *database.Store, path string) mediafiles.LibraryFolder {
	t.Helper()
	lfs, err := database.Select[mediafiles.LibraryFolder](context.Background(), s.Read(), "library_folders", "path = ?", path)
	if err != nil || len(lfs) != 1 {
		t.Fatalf("%d folders at %s: %v", len(lfs), path, err)
	}
	return lfs[0]
}

func markerOf(t *testing.T, s *database.Store, lf mediafiles.LibraryFolder) string {
	t.Helper()
	name, err := mediafiles.FolderMarker(context.Background(), s.Read(), lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func mark(t *testing.T, s *database.Store, lf mediafiles.LibraryFolder) string {
	t.Helper()
	if err := MarkFolder(context.Background(), s, lf); err != nil {
		t.Fatal(err)
	}
	name := markerOf(t, s, lf)
	if name == "" || !markerSeen(lf.Path, name) {
		t.Fatalf("marker %q is not in the folder", name)
	}
	return name
}

// unmount leaves the empty folder that is under a drive; the returned func
// mounts the drive again over it.
func unmount(t *testing.T, path string) func() {
	t.Helper()
	share, under := filepath.Join(t.TempDir(), "share"), filepath.Join(t.TempDir(), "under")
	step := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	step(os.Rename(path, share))
	step(os.Mkdir(path, 0o755))
	return func() {
		t.Helper()
		step(os.Rename(path, under))
		step(os.Rename(share, path))
	}
}

// onKind makes every folder look like it is on a filesystem of this kind.
func onKind(t *testing.T, kind string) {
	t.Helper()
	was := shareKind
	shareKind = func(string) (bool, string, error) { return kind != "", kind, nil }
	t.Cleanup(func() { shareKind = was })
}

// The first import into a new Library folder, for a movie, a show and an album:
// while its drive is not mounted it waits and puts nothing on the disk under
// it, and once the drive is back it goes on by itself.
func TestFirstImportWaitsWhileDriveIsNotMounted(t *testing.T) {
	type c struct {
		s    *database.Store
		lib  string
		dlID int64
	}
	for name, world := range map[string]func(t *testing.T) c{
		"movie": func(t *testing.T) c { w := setup(t); return c{w.s, w.lib, w.dlID} },
		"show":  func(t *testing.T) c { w := showSetup(t, []int{1, 2}, ep(1), ep(2)); return c{w.s, w.lib, w.dlID} },
		"album": func(t *testing.T) c {
			w := albumSetup(t, 1, "01 - Dawn.flac", "02 - Glass River.flac", "03 - Night Train.flac")
			return c{w.s, w.lib, w.dlID}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := world(t)
			mark(t, w.s, folderAt(t, w.s, w.lib))
			mount := unmount(t, w.lib)
			im := &Importer{Store: w.s}
			for range 2 { // the import job tries again
				if _, err := im.Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrFolderNotThere) {
					t.Fatalf("want ErrFolderNotThere, got %v", err)
				}
			}
			if ents, _ := os.ReadDir(w.lib); len(ents) != 0 {
				t.Fatalf("written under the drive: %v", ents)
			}
			mount()
			imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
			if err != nil || imp.State != "done" {
				t.Fatalf("after the drive is back: %+v %v", imp, err)
			}
		})
	}
}

// What tells one folder from another, case by case.
func TestFolderMarkerCases(t *testing.T) {
	ctx := context.Background()
	there := func(t *testing.T, s *database.Store, lf mediafiles.LibraryFolder, want bool) {
		t.Helper()
		if err := FolderThere(ctx, s.Read(), lf); (err == nil) != want || err != nil && !errors.Is(err, ErrFolderNotThere) {
			t.Fatalf("there %v, want %v: %v", err == nil, want, err)
		}
	}
	t.Run("other files under the drive prove nothing", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		mark(t, w.s, lf)
		there(t, w.s, lf, true)
		unmount(t, w.lib)
		write(t, filepath.Join(w.lib, "stray.mkv"), 10)
		there(t, w.s, lf, false)
	})
	t.Run("a marker left under the drive never counts", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		mark(t, w.s, lf) // added while the drive was away
		unmount(t, w.lib)
		there(t, w.s, lf, false)
		first := markerOf(t, w.s, lf)
		if second := mark(t, w.s, lf); second == first {
			t.Fatal("the same name again")
		}
		there(t, w.s, lf, true)
		unmount(t, w.lib)
		if err := os.WriteFile(filepath.Join(w.lib, first), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		there(t, w.s, lf, false)
	})
	t.Run("a share that comes up over a local folder is taken", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		mark(t, w.s, lf)
		unmount(t, w.lib)
		onKind(t, "nfs")
		there(t, w.s, lf, true)
		if err := KeepMarked(ctx, w.s, lf); err != nil {
			t.Fatal(err)
		}
		if n := markerOf(t, w.s, lf); !strings.HasSuffix(n, markerOnShare) || !markerSeen(w.lib, n) {
			t.Fatalf("marker %q", n)
		}
		unmount(t, w.lib) // the server's own disk is away: still a share, but empty
		there(t, w.s, lf, false)
	})
	t.Run("a drive a person took on a share is still a share", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		onKind(t, "nfs")
		if err := ChooseDrive(ctx, w.s, lf); err != nil {
			t.Fatal(err)
		}
		there(t, w.s, lf, true)
		unmount(t, w.lib) // the server's own new disk is away
		there(t, w.s, lf, false)
		if err := KeepMarked(ctx, w.s, lf); err != nil || markerSeen(w.lib, markerOf(t, w.s, lf)) {
			t.Fatalf("the empty folder was marked: %v", err)
		}
	})
	t.Run("a deleted marker is made again while the files are there", func(t *testing.T) {
		w, _, _ := upgradeWorld(t, "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS",
			"Dune.Part.Two.2024.720p.WEB.H264-OTHER")
		lf := folderAt(t, w.s, w.lib)
		DropMarker(w.lib, mark(t, w.s, lf))
		there(t, w.s, lf, true)
		if err := KeepMarked(ctx, w.s, lf); err != nil {
			t.Fatal(err)
		}
		if n := markerOf(t, w.s, lf); !markerSeen(w.lib, n) {
			t.Fatalf("marker %q", n)
		}
	})
	t.Run("a person's new, empty drive is taken with known files", func(t *testing.T) {
		w, _, _ := upgradeWorld(t, "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS",
			"Dune.Part.Two.2024.720p.WEB.H264-OTHER")
		lf := folderAt(t, w.s, w.lib)
		mark(t, w.s, lf)
		unmount(t, w.lib)
		there(t, w.s, lf, false)
		mark(t, w.s, lf) // a marker alone does not beat the known files
		there(t, w.s, lf, false)
		if err := ChooseDrive(ctx, w.s, lf); err != nil {
			t.Fatal(err)
		}
		there(t, w.s, lf, true)
		imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
		if err != nil || imp.State != "done" {
			t.Fatalf("%+v %v", imp, err)
		}
		unmount(t, w.lib)
		there(t, w.s, lf, false)
	})
	t.Run("a look-only folder is never judged by a marker", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		DropMarker(w.lib, mark(t, w.s, lf))
		lf.LookOnly = true
		there(t, w.s, lf, true)
	})
	t.Run("one stray among many known files proves nothing", func(t *testing.T) {
		w, _, oldID := upgradeWorld(t, "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS",
			"Dune.Part.Two.2024.720p.WEB.H264-OTHER")
		lf := folderAt(t, w.s, w.lib)
		mark(t, w.s, lf)
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			var f mediafiles.File
			if err := database.Get(ctx, tx, "files", oldID, &f); err != nil {
				return err
			}
			for _, rel := range []string{"stray.mkv", "b.mkv", "c.mkv"} {
				n := f
				n.Meta, n.SlotIDs, n.RelativePath = database.Meta{}, []int64{}, rel
				if _, err := database.Insert(tx, "files", &n, domain.System); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		unmount(t, w.lib)
		write(t, filepath.Join(w.lib, "stray.mkv"), 10)
		there(t, w.s, lf, false)
	})
	t.Run("files a person tagged again still show the drive", func(t *testing.T) {
		w, _, _ := upgradeWorld(t, "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS",
			"Dune.Part.Two.2024.720p.WEB.H264-OTHER")
		lf := folderAt(t, w.s, w.lib)
		DropMarker(w.lib, mark(t, w.s, lf))
		if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE files SET size = size + 1"); return err }); err != nil {
			t.Fatal(err)
		}
		there(t, w.s, lf, true)
		if err := KeepMarked(ctx, w.s, lf); err != nil || !markerSeen(w.lib, markerOf(t, w.s, lf)) {
			t.Fatalf("no new marker: %v", err)
		}
	})
	t.Run("a folder from before is judged as before", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		if err := KeepMarked(ctx, w.s, lf); err != nil {
			t.Fatal(err)
		}
		if n := markerOf(t, w.s, lf); n != "" {
			t.Fatalf("marked without a proof: %q", n)
		}
		there(t, w.s, lf, true)
		for _, kind := range []string{"fuse", "9p", "fakeowner", "tmpfs"} { // the disk under these can look the same
			onKind(t, kind)
			if err := KeepMarked(ctx, w.s, lf); err != nil || markerOf(t, w.s, lf) != "" {
				t.Fatalf("%s: marked, %v", kind, err)
			}
		}
		onKind(t, "cifs")
		if err := KeepMarked(ctx, w.s, lf); err != nil || markerOf(t, w.s, lf) == "" {
			t.Fatalf("not marked on a share: %v", err)
		}
	})
	t.Run("a folder that takes no marker still works", func(t *testing.T) {
		w := setup(t)
		lf := folderAt(t, w.s, w.lib)
		gone := lf
		gone.Path = filepath.Join(w.lib, "not", "there")
		if err := MarkFolder(ctx, w.s, gone); err != nil || markerOf(t, w.s, lf) != "" {
			t.Fatalf("%q %v", markerOf(t, w.s, lf), err)
		}
		there(t, w.s, lf, true)
	})
}

// A drive that goes away while the files are copied: nothing is written down,
// the download stays, and the import does it all again once the drive is back.
func TestImportWhileDriveGoesAway(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1, 2}, ep(1), ep(2))
	mark(t, w.s, folderAt(t, w.s, w.lib))
	var mount func()
	n := 0
	im := &Importer{Store: w.s, Ops: Ops{Link: func(from, to string) error {
		if n++; n == 2 {
			mount = unmount(t, w.lib)
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
		}
		return os.Link(from, to)
	}}}
	if _, err := im.Import(ctx, w.dlID, false, domain.System); !errors.Is(err, ErrFolderNotThere) {
		t.Fatalf("want ErrFolderNotThere, got %v", err)
	}
	var files int
	_ = w.s.Read().QueryRow("SELECT count(*) FROM files").Scan(&files)
	if files != 0 {
		t.Fatalf("%d files written down", files)
	}
	mount()
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("%+v %v", imp, err)
	}
	for _, e := range []int{1, 2} {
		sl := w.slot(t, e)
		if sl.FileID == nil || !exists(filepath.Join(w.lib, filepath.FromSlash(w.file(t, *sl.FileID).RelativePath))) {
			t.Fatalf("E%d is not in the Library", e)
		}
	}
}

// The drive often goes away because the PC shuts down, which stops the import
// too: the only copy of a moved file still goes back.
func TestMovedFileGoesBackWhenTheAppStops(t *testing.T) {
	w := usenetWorld(t)
	mark(t, w.s, folderAt(t, w.s, w.lib))
	ctx, stop := context.WithCancel(context.Background())
	im := &Importer{Store: w.s, MayMove: mayMove, Ops: Ops{Move: func(from, to string) error {
		unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		defer stop()
		return renameNoReplace(from, to)
	}}}
	if _, err := im.Import(ctx, w.dlID, false, domain.System); err == nil {
		t.Fatal("no error")
	}
	if !exists(filepath.Join(w.dl, relName+".mkv")) {
		t.Fatal("the only copy stayed under the drive")
	}
}

// An import by hand that moves a file keeps the original when the drive goes away.
func TestByHandKeepsTheOriginalWithoutItsDrive(t *testing.T) {
	w := setup(t)
	mark(t, w.s, folderAt(t, w.s, w.lib))
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE slots SET state = 'wanted'"); return err }); err != nil {
		t.Fatal(err)
	}
	src, to := filepath.Join(w.dl, relName+".mkv"), ""
	im := &Importer{Store: w.s, SavePath: w.dl, Ops: Ops{Link: func(from, target string) error {
		to = target
		unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.Link(from, target)
	}}}
	res, err := im.ImportByHand(context.Background(), []ByHandItem{{Path: src, SlotID: w.slotID, Mode: "move"}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "refused" || to == "" {
		t.Fatalf("%+v %v", res, err)
	}
	if !exists(src) || exists(to) {
		t.Fatalf("original there %v, file under the drive %v", exists(src), exists(to))
	}
}

// The same with a file of the same name in the Library: the new file under the
// drive does not count as that one.
func TestByHandReplaceKeepsTheOriginalWithoutItsDrive(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	mark(t, w.s, folderAt(t, w.s, w.lib))
	if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE slots SET state = 'wanted'"); return err }); err != nil {
		t.Fatal(err)
	}
	first, src := filepath.Join(w.dl, relName+".mkv"), filepath.Join(w.dl, "again", relName+".mkv")
	write(t, src, 4096)
	res, err := (&Importer{Store: w.s, SavePath: w.dl}).ImportByHand(ctx, []ByHandItem{{Path: first, SlotID: w.slotID}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "placed" {
		t.Fatalf("%+v %v", res, err)
	}
	to := ""
	var mount func()
	im := &Importer{Store: w.s, SavePath: w.dl, Ops: Ops{Link: func(from, target string) error {
		to, mount = target, unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.Link(from, target)
	}}}
	res, err = im.ImportByHand(ctx, []ByHandItem{{Path: src, SlotID: w.slotID, Mode: "move", Replace: true}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "refused" || filepath.Clean(to) != filepath.Clean(res[0].Target) {
		t.Fatalf("%+v %v, placed at %q", res, err, to)
	}
	if !exists(src) || exists(to) {
		t.Fatalf("original there %v, file under the drive %v", exists(src), exists(to))
	}
	mount()
	olds, err := database.Select[mediafiles.File](ctx, w.s.Read(), "files", "hold_unresolved = 1")
	if err != nil || len(olds) != 1 || !exists(filepath.Join(w.lib, filepath.FromSlash(olds[0].RelativePath))) {
		t.Fatalf("the old file is not listed: %+v %v", olds, err)
	}
}

// The app was killed after it moved the only copy under the drive: the file goes
// back also while the drive is still away.
func TestMovedFileGoesBackAfterAKill(t *testing.T) {
	w := usenetWorld(t)
	mark(t, w.s, folderAt(t, w.s, w.lib))
	src, target := filepath.Join(w.dl, relName+".mkv"), ""
	im := &Importer{Store: w.s, MayMove: mayMove, Ops: Ops{Move: func(from, to string) error {
		target = to
		unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return renameNoReplace(from, to)
	}}}
	importsAway(t, im, w.dlID, 1)
	if err := os.Rename(src, target); err != nil { // as if it was never put back
		t.Fatal(err)
	}
	importsAway(t, &Importer{Store: w.s, MayMove: mayMove}, w.dlID, 1)
	if !exists(src) {
		t.Fatal("the only copy stayed under the drive")
	}
}

// A drive that goes away and is back before the last episode: the one that went
// under it is noticed at once. It is not written down as there, a moved one is
// back with its download, and it is placed again.
func TestEpisodeUnderADriveThatCameBack(t *testing.T) {
	for _, c := range []struct {
		name         string
		moves, early bool // early: the drive is back before the next episode
	}{{"linked", false, false}, {"moved", true, false}, {"back at once", false, true}} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			w := showSetup(t, []int{1, 2, 3}, ep(1), ep(2), ep(3))
			ops := Ops{}
			var mount func()
			n := 0
			on := func(put func(from, to string) error) func(from, to string) error {
				return func(from, to string) error {
					if n++; n == 3 && !c.early {
						mount()
					}
					if n != 2 {
						return put(from, to)
					}
					mount = unmount(t, w.lib)
					if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
						return err
					}
					err := put(from, to)
					if c.early {
						mount()
					}
					return err
				}
			}
			if ops.Link = on(os.Link); c.moves {
				ops = Ops{Move: on(renameNoReplace)}
				usenet(t, w.s)
			}
			mark(t, w.s, folderAt(t, w.s, w.lib))
			importsAway(t, &Importer{Store: w.s, MayMove: mayMove, Ops: ops}, w.dlID, 1)
			if n != 2 || !exists(filepath.Join(w.dl, packName, ep(2))) {
				t.Fatalf("%d files placed, E2 with its download %v", n, exists(filepath.Join(w.dl, packName, ep(2))))
			}
			if !c.early {
				mount()
			}
			imp, err := (&Importer{Store: w.s, MayMove: mayMove}).Import(ctx, w.dlID, false, domain.System)
			if err != nil || imp.State != "done" {
				t.Fatalf("%+v %v", imp, err)
			}
			for _, e := range []int{1, 2, 3} {
				sl := w.slot(t, e)
				if sl.FileID == nil || !exists(filepath.Join(w.lib, filepath.FromSlash(w.file(t, *sl.FileID).RelativePath))) {
					t.Fatalf("E%d is not in the Library", e)
				}
			}
		})
	}
}

// Another program may convert a file while the next ones are still copied: the
// drive is there, so the import does not wait.
func TestImportEndsWhenAnotherProgramRenamesAFile(t *testing.T) {
	w := showSetup(t, []int{1, 2}, ep(1), ep(2))
	mark(t, w.s, folderAt(t, w.s, w.lib))
	first := ""
	im := &Importer{Store: w.s, Ops: Ops{Link: func(from, to string) error {
		if first == "" {
			first = to
		} else if err := os.Rename(first, strings.TrimSuffix(first, filepath.Ext(first))+".mp4"); err != nil {
			return err
		}
		return os.Link(from, to)
	}}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("%+v %v", imp, err)
	}
}

// usenet makes the download one from Usenet, whose files are moved.
func usenet(t *testing.T, s *database.Store) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE downloaders SET adapter = 'sabnzbd', protocol = 'usenet'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// importsAway runs the import again while its drive is away: it waits and writes
// nothing down.
func importsAway(t *testing.T, im *Importer, dlID int64, times int) {
	t.Helper()
	for range times {
		if _, err := im.Import(context.Background(), dlID, false, domain.System); !errors.Is(err, ErrFolderNotThere) {
			t.Fatalf("want ErrFolderNotThere, got %v", err)
		}
	}
}

// A Usenet download is moved, so its file is the only one. One that was moved
// under the drive while it went away goes back at once, and the one that got to
// the drive before is found again, however often the import tried meanwhile.
func TestMovedFilesSurviveADriveThatGoesAway(t *testing.T) {
	for _, tries := range []int{0, 2} {
		ctx := context.Background()
		w := showSetup(t, []int{1, 2}, ep(1), ep(2))
		usenet(t, w.s)
		mark(t, w.s, folderAt(t, w.s, w.lib))
		var mount func()
		n := 0
		im := &Importer{Store: w.s, MayMove: mayMove, Ops: Ops{Move: func(from, to string) error {
			if n++; n == 2 {
				mount = unmount(t, w.lib)
				if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
					return err
				}
			}
			return renameNoReplace(from, to)
		}}}
		importsAway(t, im, w.dlID, 1)
		if !exists(filepath.Join(w.dl, packName, ep(2))) {
			t.Fatal("the file moved under the drive was not put back")
		}
		im = &Importer{Store: w.s, MayMove: mayMove}
		importsAway(t, im, w.dlID, tries)
		mount()
		imp, err := im.Import(ctx, w.dlID, false, domain.System)
		if err != nil || imp.State != "done" {
			t.Fatalf("%d tries: %+v %v", tries, imp, err)
		}
		for _, e := range []int{1, 2} {
			sl := w.slot(t, e)
			if sl.FileID == nil || !exists(filepath.Join(w.lib, filepath.FromSlash(w.file(t, *sl.FileID).RelativePath))) {
				t.Fatalf("%d tries: E%d is not in the Library", tries, e)
			}
		}
	}
}

// An upgrade that lost its drive after it set the old episode aside: the old one
// stays in Recently deleted, however often the import tried meanwhile.
func TestOldEpisodeSurvivesADriveThatGoesAway(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1}, ep(1))
	rel := w.folder + "/Season 1/Copper Valley - S01E01 - The Mill 1080p WEB.mkv"
	write(t, filepath.Join(w.lib, filepath.FromSlash(rel)), 100)
	old := "Copper.Valley.S01E01.720p.WEB.H264-OTHER"
	var oldID int64
	if err := w.s.Write(ctx, func(tx *sql.Tx) (err error) {
		if oldID, err = database.Insert(tx, "files", &mediafiles.File{SlotIDs: []int64{w.slots[1]}, VersionID: w.vID, RelativePath: rel, Size: 100, AddedAt: time.Now().Add(-time.Hour),
			Languages: []string{}, MediaInfo: map[string]any{}, ReleaseName: &old, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}, domain.System); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", oldID, w.slots[1])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	mark(t, w.s, folderAt(t, w.s, w.lib))
	var mount func()
	im := &Importer{Store: w.s, Ops: Ops{Link: func(from, to string) error {
		mount = unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.Link(from, to)
	}}}
	for range 2 { // it goes away again during the next try
		importsAway(t, im, w.dlID, 1)
		importsAway(t, &Importer{Store: w.s}, w.dlID, 2)
		mount()
	}
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("%+v %v", imp, err)
	}
	was := w.file(t, oldID)
	if !strings.HasPrefix(was.RelativePath, HoldingDir+"/") || !exists(filepath.Join(w.lib, filepath.FromSlash(was.RelativePath))) {
		t.Fatalf("the old episode is lost: %s %s", was.State, was.RelativePath)
	}
}

// With the only film set aside a folder looks empty. The film shows the drive.
func TestDriveIsSeenByTheCopySetAside(t *testing.T) {
	ctx := context.Background()
	w, _, _ := upgradeWorld(t, "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.2160p.WEB.H264-HOLYARRS",
		"Dune.Part.Two.2024.720p.WEB.H264-OTHER")
	lf := folderAt(t, w.s, w.lib)
	unmount(t, w.lib)
	held := filepath.Join(w.lib, HoldingDir, "2026-01-01", "old.mkv")
	im, imp := &Importer{Store: w.s}, &mediafiles.Import{DownloadID: &w.dlID, Result: []mediafiles.PlaceResult{{HeldAside: held}}}
	if err := im.stillThere(ctx, lf, imp, domain.System); !errors.Is(err, ErrFolderNotThere) {
		t.Fatalf("want ErrFolderNotThere, got %v", err)
	}
	write(t, held, 10)
	if err := im.stillThere(ctx, lf, imp, domain.System); err != nil {
		t.Fatal(err)
	}
}
