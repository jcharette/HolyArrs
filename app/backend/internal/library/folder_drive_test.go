package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func markerFiles(t *testing.T, dir string) int {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".holyarrs-folder-") {
			n++
		}
	}
	return n
}

// dropDrive leaves the empty folder that is under a drive.
func dropDrive(t *testing.T, dir string) (back func()) {
	t.Helper()
	share := filepath.Join(t.TempDir(), "share")
	if err := os.Rename(dir, share); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(share, dir); err != nil {
			t.Fatal(err)
		}
	}
}

// A move into a new Library folder whose drive is not mounted moves nothing, for
// a movie, a show and an artist, and works once the drive is back.
func TestMoveIntoNewFolderWithoutItsDrive(t *testing.T) {
	for _, kind := range []string{"movie", "show", "artist"} {
		t.Run(kind, func(t *testing.T) {
			w := newMoveWorld(t, kind, duneDir+"/a.mkv", duneDir+"/b.mkv")
			back := dropDrive(t, w.to.Path)
			if j := w.move(1); j.State != "failed" {
				t.Fatalf("job %s", j.State)
			}
			w.whole(w.from, w.to)
			if ents, _ := os.ReadDir(w.to.Path); len(ents) != 0 {
				t.Fatalf("written under the drive: %v", ents)
			}
			back()
			if j := w.move(2); j.State != "done" {
				t.Fatalf("job %s: %+v", j.State, j.Error)
			}
			w.whole(w.to, w.from)
		})
	}
}

// The folder check says so, a person can say the drive is right, and the marker
// goes away with the Library folder.
func TestFolderCheckTellsAnotherDrive(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "movie"}, nil, domain.System)
	if err != nil || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("%d markers, %v", markerFiles(t, lf.Path), err)
	}
	check := func(quick bool) mediafiles.LibraryFolder {
		t.Helper()
		n, _, err := RecheckFolder(ctx, s, lf.ID, nil, domain.System, quick)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := check(false); n.Health != "ok" || folderView(n).OtherDrive || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("%+v", n)
	}
	dropDrive(t, lf.Path)
	for _, quick := range []bool{true, false} {
		if n := check(quick); n.Health != "missing" || !folderView(n).OtherDrive || markerFiles(t, lf.Path) != 0 {
			t.Fatalf("quick %v: %+v", quick, n)
		}
	}
	if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{ThisDrive: true}, domain.System); err != nil {
		t.Fatal(err)
	}
	if n := check(false); n.Health != "ok" || folderView(n).OtherDrive || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("after a person said it is right: %+v", n)
	}
	other := t.TempDir()
	if _, err := ChangeFolderPath(ctx, s, lf.ID, other, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	if markerFiles(t, lf.Path) != 0 || markerFiles(t, other) != 1 {
		t.Fatalf("after a new path: %d in the old folder, %d in the new one", markerFiles(t, lf.Path), markerFiles(t, other))
	}
	if err := DeleteFolder(ctx, s, lf.ID); err != nil || markerFiles(t, other) != 0 {
		t.Fatalf("%d markers after the folder left the Library, %v", markerFiles(t, other), err)
	}
}

// Nothing is written into a look-only folder.
func TestLookOnlyFolderGetsNoMarker(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "movie", LookOnly: true}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := RecheckFolder(ctx, s, lf.ID, nil, domain.System, false); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(lf.Path); len(ents) != 0 {
		t.Fatalf("written: %v", ents)
	}
}

// The first check that can write to a folder marks it, and so does turning look
// only off. The health check and the folder list say the same.
func TestFolderIsMarkedOnceItCanBe(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "movie", LookOnly: true}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{LookOnly: &off}, domain.System); err != nil || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("look only off: %d markers, %v", markerFiles(t, lf.Path), err)
	}
	set := func(q string) mediafiles.LibraryFolder {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, lf.ID); return err }); err != nil {
			t.Fatal(err)
		}
		var n mediafiles.LibraryFolder
		if err := database.Get(ctx, s.Read(), "library_folders", lf.ID, &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	dropDrive(t, lf.Path)
	set("UPDATE library_folders SET marker = '', health = 'read_only' WHERE id = ?") // it could not be written to until now
	if _, _, err := RecheckFolder(ctx, s, lf.ID, nil, domain.System, false); err != nil || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("writable now: %d markers, %v", markerFiles(t, lf.Path), err)
	}
	same := "UPDATE library_folders SET label = label WHERE id = ?"
	back := dropDrive(t, lf.Path)
	if lost, err := NoteDrive(ctx, s, set(same)); !lost || err != nil || !folderView(set(same)).OtherDrive {
		t.Fatalf("lost %v, %v", lost, err)
	}
	back()
	if lost, err := NoteDrive(ctx, s, set(same)); lost || err != nil || folderView(set(same)).OtherDrive || set(same).Health != "ok" {
		t.Fatalf("lost %v, %v", lost, err)
	}
}

// A folder with only a marker in it is empty: files the Library knows there may
// be on a drive that is away.
func TestFolderWithOnlyAMarkerIsEmpty(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	if markerFiles(t, lf.Path) != 1 {
		t.Fatal("no marker")
	}
	if got := unreachable(lf.Path, 1); got != "the folder is empty" {
		t.Fatalf("got %q", got)
	}
	writeFile(t, filepath.Join(lf.Path, "a.mkv"), "x")
	if got := unreachable(lf.Path, 1); got != "" {
		t.Fatalf("got %q", got)
	}
}

// Files put under a drive before this was there: the drive is back and empty,
// and the Library knows files in it. Settings says so, and a person can go on.
func TestEmptyFolderWithKnownFilesCanBeTaken(t *testing.T) {
	_, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, duneDir+"/a.mkv", "x", "imported")
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE library_folders SET marker = ''"); return err }); err != nil {
		t.Fatal(err)
	}
	dropDrive(t, lf.Path)
	n, _, err := RecheckFolder(ctx, s, lf.ID, nil, domain.System, false)
	if err != nil || !folderView(n).OtherDrive || importer.FolderThere(ctx, s.Read(), lf) == nil {
		t.Fatalf("%+v %v", n, err)
	}
	if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{ThisDrive: true}, domain.System); err != nil {
		t.Fatal(err)
	}
	n, _, err = RecheckFolder(ctx, s, lf.ID, nil, domain.System, false)
	if err != nil || n.Health != "ok" || importer.FolderThere(ctx, s.Read(), lf) != nil {
		t.Fatalf("%+v %v", n, err)
	}
}

// The timed check makes the marker of a folder that has its files: one from
// before this was there, and one whose marker a clean-up tool deleted.
func TestTimedCheckMakesTheMarkerAgain(t *testing.T) {
	_, s, lf, id := renameWorld(t)
	ctx := context.Background()
	check := func(quick bool, want int) {
		t.Helper()
		if n, _, err := RecheckFolder(ctx, s, lf.ID, nil, domain.System, quick); err != nil || !(Health{State: n.Health}).Usable() || markerFiles(t, lf.Path) != want {
			t.Fatalf("%d markers, %+v %v", markerFiles(t, lf.Path), n, err)
		}
	}
	noMarker := func() {
		t.Helper()
		files, _ := filepath.Glob(filepath.Join(lf.Path, ".holyarrs-folder-*"))
		for _, p := range files {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(false, markerFiles(t, lf.Path))
	noMarker()
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE library_folders SET marker = ''"); return err }); err != nil {
		t.Fatal(err)
	}
	check(true, 0) // from before, still empty: judged as before
	putFile(t, s, lf, id, duneDir+"/a.mkv", "x", "imported")
	check(true, 1)
	noMarker()
	check(true, 1)
	noMarker()
	if err := (&Service{Store: s}).MarkFolders(ctx); err != nil || markerFiles(t, lf.Path) != 1 {
		t.Fatalf("at the start: %d markers, %v", markerFiles(t, lf.Path), err)
	}
}

// The files no rescan knows go last. When the drive goes away by then they stay
// in the old folder.
func TestLooseFilesStayWithoutTheNewDrive(t *testing.T) {
	w := newMoveWorld(t, "movie", duneDir+"/a.mkv")
	for _, n := range []string{"b-extra.txt", "c-extra.txt"} {
		writeFile(t, w.at(w.from, duneDir+"/"+n), n)
	}
	w.twoDisks(func(_, to string) error {
		if filepath.Base(to) != "b-extra.txt" {
			return nil
		}
		dropDrive(t, w.to.Path)
		return os.MkdirAll(filepath.Dir(to), 0o755)
	})
	if j := w.move(1); j.State != "done" {
		t.Fatalf("job %s: %+v", j.State, j.Error)
	}
	for _, n := range []string{"b-extra.txt", "c-extra.txt", "poster.jpg"} {
		if _, err := os.Lstat(w.at(w.from, duneDir+"/"+n)); err != nil {
			t.Errorf("%s left the old folder: %v", n, err)
		}
	}
}

// A disk without room for the title twice loses each old file as soon as its
// copy is complete. A copy under a drive that went away takes none, also when
// the drive is back before the next file.
func TestFullDiskMoveKeepsTheOldFileWithoutTheNewDrive(t *testing.T) {
	w := newShow(t)
	var back func()
	w.twoDisks(func(_, to string) error {
		if len(w.copied) == 1 {
			back = dropDrive(t, w.to.Path)
			return os.MkdirAll(filepath.Dir(to), 0o755)
		}
		if len(w.copied) == 2 {
			if err := os.Rename(w.to.Path, filepath.Join(t.TempDir(), "under")); err != nil {
				return err
			}
			if err := os.Mkdir(w.to.Path, 0o755); err != nil {
				return err
			}
			back()
		}
		return nil
	})
	w.room(little, little)
	w.move(1)
	for _, rel := range w.rels {
		if !onDisk(w.from, rel) {
			t.Errorf("%s left the old folder", rel)
		}
	}
	if len(w.copied) != 1 {
		t.Errorf("copied %v, want only the first", w.copied)
	}
}

// The folder under a drive can be one HolyArrs cannot write to. Both checks say
// the same about it, so it does not go back and forth.
func TestReadOnlyFolderUnderADriveIsAnotherDrive(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	readOnly := Health{State: "read_only", Reason: "cannot write here"}
	if h := checkDrive(ctx, s, lf, readOnly); h.State != "read_only" {
		t.Fatalf("%+v with its marker", h)
	}
	dropDrive(t, lf.Path)
	if h := checkDrive(ctx, s, lf, readOnly); h.State != "missing" || h.Reason != otherDriveNote {
		t.Fatalf("%+v without its drive", h)
	}
}
