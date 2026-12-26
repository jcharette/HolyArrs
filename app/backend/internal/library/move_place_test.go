package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// moveWorld is a title with its files and artwork in one Library folder, and
// an empty Library folder to move it to.
type moveWorld struct {
	t        *testing.T
	s        *database.Store
	from, to mediafiles.LibraryFolder
	id       int64
	dir      string   // the title's folder, "" when it lies loose in a flat one
	rels     []string // its Files, in the order they move
	copied   []string // what the copy hook of twoDisks was asked for
	after    func(from string)
}

const duneDir = "Dune - Part Two (2024)"

func newMoveWorld(t *testing.T, kind string, rels ...string) *moveWorld {
	t.Helper()
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	folder := map[string]string{"movie": "movie", "show": "show", "artist": "music"}[kind]
	w := &moveWorld{t: t, s: s, from: from, id: id, rels: rels, dir: duneDir}
	if !strings.Contains(rels[0], "/") {
		w.dir = ""
	}
	w.write("UPDATE titles SET kind = ? WHERE id = ?", kind, id)
	w.write("UPDATE library_folders SET kind = ?, flat = ? WHERE id = ?", folder, w.dir == "", from.ID)
	if w.dir == "" {
		w.write("UPDATE versions SET folder_name = '' WHERE title_id = ?", id)
	}
	for _, rel := range rels {
		f := putFile(t, s, from, id, rel, "x", "adopted")
		// An import and a scan write down the size on disk; putFile does not.
		w.write("UPDATE files SET size = ? WHERE id = ?", len("video:"+rel), f.ID)
	}
	if w.dir != "" {
		writeFile(t, w.at(from, duneDir+"/poster.jpg"), "poster")
	}
	to, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: folder, Flat: w.dir == ""}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	w.to = to
	return w
}

func newShow(t *testing.T) *moveWorld {
	t.Helper()
	return newMoveWorld(t, "show", duneDir+"/Season 01/e1.mkv", duneDir+"/Season 01/e2.mkv", duneDir+"/Season 02/e1.mkv")
}

func (w *moveWorld) write(q string, args ...any) {
	w.t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
		w.t.Fatal(err)
	}
}

func (w *moveWorld) at(lf mediafiles.LibraryFolder, rel string) string {
	return filepath.Join(lf.Path, filepath.FromSlash(rel))
}

// move moves the title and returns how the Job ended, the nth of this test.
func (w *moveWorld) move(nth int) domain.Job {
	w.t.Helper()
	svc, q, _ := runQueue(w.t, w.s, nil)
	defer q.Stop()
	if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
		w.t.Fatal(err)
	}
	return waitJobs(w.t, w.s, nth)[nth-1]
}

// whole checks that the title is complete in the Library folder in, that
// nothing of it is in the other one, and that the Library says so.
func (w *moveWorld) whole(in, notIn mediafiles.LibraryFolder) {
	w.t.Helper()
	rels := w.rels
	if w.dir != "" {
		rels = append([]string{w.dir + "/poster.jpg"}, rels...)
	}
	for _, rel := range rels {
		want := "video:" + rel
		if strings.HasSuffix(rel, ".jpg") {
			want = "poster"
		}
		if b, _ := os.ReadFile(w.at(in, rel)); string(b) != want {
			w.t.Errorf("%s holds %q in the folder it belongs in", rel, b)
		}
		if _, err := os.Lstat(w.at(notIn, rel)); err == nil {
			w.t.Errorf("%s is in the other folder too", rel)
		}
	}
	if w.dir != "" {
		if _, err := os.Lstat(w.at(notIn, w.dir)); err == nil {
			w.t.Errorf("the title's folder is still in the other Library folder")
		}
	}
	var folder int64
	if err := w.s.Read().QueryRow("SELECT library_folder_id FROM versions WHERE title_id = ? AND is_main = 1", w.id).Scan(&folder); err != nil {
		w.t.Fatal(err)
	}
	if folder != in.ID {
		w.t.Errorf("the Library has it in folder %d, want %d", folder, in.ID)
	}
}

// says checks that the title's history tells of the move once, and how.
func (w *moveWorld) says(want string) {
	w.t.Helper()
	var n int
	var got string
	if err := w.s.ReadEvents().QueryRow("SELECT count(*), COALESCE(max(summary), '') FROM events WHERE kind = ? AND title_id = ?", domain.EventTitleMoved, w.id).Scan(&n, &got); err != nil {
		w.t.Fatal(err)
	}
	if n != 1 || got != want {
		w.t.Errorf("%d events, %q, want one: %q", n, got, want)
	}
}

// twoDisks makes every move a copy; before runs ahead of each one and can
// refuse it, w.after follows it.
func (w *moveWorld) twoDisks(before func(from, to string) error) {
	crossDevice(w.t)
	copyFile = func(from, to string) error {
		w.copied = append(w.copied, filepath.Base(filepath.Dir(from))+"/"+filepath.Base(from))
		if before != nil {
			if err := before(from, to); err != nil {
				return err
			}
		}
		if err := importer.CopyNoReplace(from, to); err != nil {
			return err
		}
		if w.after != nil {
			w.after(from)
		}
		return nil
	}
	w.t.Cleanup(func() { copyFile = importer.CopyNoReplace })
}

// little is room for each File of a show, not for all three.
const little = importer.MinFreeSpace + 100

// room makes up how much is free on the two disks (-1: unknown), also for the
// check before each copy.
func (w *moveWorld) room(from, to int64) {
	freeSpace = func(p string) int64 {
		if strings.HasPrefix(p, w.to.Path) {
			return to
		}
		return from
	}
	checkSpace = func(dir string, size int64) error {
		if free := freeSpace(dir); free >= 0 && free < size+importer.MinFreeSpace {
			return errors.New("no room for this file")
		}
		return nil
	}
	w.t.Cleanup(func() { freeSpace, checkSpace = importer.FreeSpace, importer.CheckSpace })
}

// stopAt moves the title and stops the app while the nth copy is made, as an
// update or a restart does.
func (w *moveWorld) stopAt(nth int) {
	w.t.Helper()
	var q *jobs.Queue
	ready, stopped := make(chan struct{}), make(chan struct{})
	w.twoDisks(func(string, string) error {
		if len(w.copied) == nth {
			<-ready
			go func() { q.Stop(); close(stopped) }()
			time.Sleep(200 * time.Millisecond) // the Job's context ends at once, Stop waits for the Job
		}
		return nil
	})
	svc, queue, _ := runQueue(w.t, w.s, nil)
	q = queue
	if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
		w.t.Fatal(err)
	}
	close(ready)
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		w.t.Fatal("the app did not stop")
	}
}

// start starts the app again and returns how the nth Job ended.
func (w *moveWorld) start(nth int) domain.Job {
	w.t.Helper()
	_, q, _ := runQueue(w.t, w.s, nil)
	defer q.Stop()
	return waitJobs(w.t, w.s, nth)[nth-1]
}

// unplug takes the drive of a Library folder away: its empty folder stays, or
// one with these folders in it.
func (w *moveWorld) unplug(lf mediafiles.LibraryFolder, holds ...string) (plug func()) {
	w.t.Helper()
	away := lf.Path + "-away"
	if err := errors.Join(os.Rename(lf.Path, away), os.Mkdir(lf.Path, 0o755)); err != nil {
		w.t.Error(err)
	}
	for _, name := range holds {
		if err := os.Mkdir(filepath.Join(lf.Path, name), 0o755); err != nil {
			w.t.Error(err)
		}
	}
	return func() {
		w.t.Helper()
		if ents, _ := os.ReadDir(lf.Path); len(ents) != len(holds) {
			w.t.Errorf("%v was made in the folder of a drive that is gone", ents)
		}
		if err := errors.Join(os.RemoveAll(lf.Path), os.Rename(away, lf.Path)); err != nil {
			w.t.Error(err)
		}
	}
}

// cutOff moves the title and lets the app go down as a file whose name ends in
// at is copied: half a copy of a File stays, and what then does. A drive that
// is late (nil: none) is away when the move goes on. The move waits for it,
// minutes and not seconds, puts nothing into its empty folder, and starts at
// once when the person presses Move again.
func (w *moveWorld) cutOff(at string, late *mediafiles.LibraryFolder, then func()) domain.Job {
	w.t.Helper()
	var plug func()
	down := false
	w.twoDisks(func(from, to string) error {
		if down || !strings.HasSuffix(filepath.ToSlash(from), at) {
			return nil
		}
		down = true
		then()
		if at != "poster.jpg" {
			writeFile(w.t, filepath.Join(filepath.Dir(to), ".holyarrs-123456.part"), "half a copy")
		}
		if late != nil {
			// On the local disk under the share lies what was once put there
			// while it was away.
			lies := []string{importer.HoldingDir}
			if w.dir != "" && (late == &w.to || at != "poster.jpg") {
				lies = append(lies, "Another title")
			}
			plug = w.unplug(*late, lies...)
		}
		panic("the app went down")
	})
	svc, q, _ := runQueue(w.t, w.s, nil)
	defer q.Stop()
	press := func() {
		if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
			w.t.Fatal(err)
		}
	}
	press()
	if late != nil {
		var j domain.Job
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if err := database.Get(context.Background(), w.s.Read(), "jobs", 1, &j); err != nil {
				w.t.Fatal(err)
			}
			if j.Error != nil && !strings.Contains(j.Error.Message, "panicked") {
				break
			}
		}
		if j.State != "queued" || j.Error == nil || !strings.Contains(j.Error.Message, "not mounted") || time.Until(j.RunAfter) < time.Minute {
			w.t.Fatalf("move %s, next try %s: %+v", j.State, j.RunAfter, j.Error)
		}
		plug()
		press()
	}
	return waitJobs(w.t, w.s, 1)[0]
}

// failed checks that the move ended for good after so many tries, and why.
func (w *moveWorld) failed(j domain.Job, tries int, why string) {
	w.t.Helper()
	if j.State != "failed" || j.Attempt != tries || !strings.Contains(j.Error.Message, why) {
		w.t.Fatalf("move %s after %d tries, want failed after %d with %q: %+v", j.State, j.Attempt, tries, why, j.Error)
	}
}

func (w *moveWorld) worked(j domain.Job) {
	w.t.Helper()
	if j.State != "done" {
		w.t.Fatalf("move %s: %+v", j.State, j.Error)
	}
	w.whole(w.to, w.from)
}

var errDisk = errors.New("input/output error")

// Every kind and shape, on every kind of disk: a move that fails at its last
// file leaves the title whole in the old folder and is not tried again; once
// the cause is gone it works.
func TestMoveFailsWholeAndWorksLater(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		rels       []string
	}{
		{"movie", "movie", []string{duneDir + "/Dune.mkv"}},
		{"movie in two parts", "movie", []string{duneDir + "/Dune cd1.mkv", duneDir + "/Dune cd2.mkv"}},
		{"flat movie", "movie", []string{"Dune cd1.mkv", "Dune cd2.mkv"}},
		{"show", "show", []string{duneDir + "/Season 01/e1.mkv", duneDir + "/Season 01/e2.mkv", duneDir + "/Season 02/e1.mkv"}},
		{"artist", "artist", []string{duneDir + "/Old Days (2001)/01.flac", duneDir + "/New Days (2010)/01.flac"}},
	} {
		for _, disks := range []string{"one disk", "one disk without hard links", "two disks"} {
			t.Run(c.name+", "+disks, func(t *testing.T) {
				w := newMoveWorld(t, c.kind, c.rels...)
				last := w.at(w.from, c.rels[len(c.rels)-1])
				bad := true
				refused := func(from string) bool { return from == last && bad }
				switch disks {
				case "one disk":
					linkFile = func(from, to string) error {
						if refused(from) {
							return os.ErrExist // something is there by now
						}
						return os.Link(from, to)
					}
				case "one disk without hard links":
					linkFile = func(string, string) error { return errors.ErrUnsupported }
					renameFile = func(from, to string) error {
						if refused(from) {
							return os.ErrExist
						}
						return importer.RenameNoReplace(from, to)
					}
				default:
					w.twoDisks(func(from, _ string) error {
						if refused(from) {
							return errDisk
						}
						return nil
					})
				}
				t.Cleanup(func() { linkFile, renameFile = os.Link, importer.RenameNoReplace })
				tries := 1
				if len(c.rels) == 1 {
					tries = 5 // nothing was placed yet, so it is tried again as before
				}
				w.failed(w.move(1), tries, "moving "+last)
				w.whole(w.from, w.to)
				if n := len(w.copied); disks == "two disks" && len(c.rels) > 1 && n != len(c.rels) {
					t.Errorf("%d copies %v, want each file once and none back", n, w.copied)
				}
				bad = false
				w.worked(w.move(2))
			})
		}
	}
}

// The old files stay until the Library is written, so a crash at any moment
// leaves the title whole where the Library has it.
func TestMoveKeepsTheOldFilesUntilTheLibraryFollows(t *testing.T) {
	for _, disks := range []string{"one disk", "two disks"} {
		t.Run(disks, func(t *testing.T) {
			w := newShow(t)
			all := func(from, _ string) error {
				for _, rel := range w.rels {
					// The poster follows after the Library, everything else before it.
					if !strings.HasSuffix(from, "poster.jpg") && !onDisk(w.from, rel) {
						t.Errorf("%s left the old folder before %s was placed", rel, from)
					}
				}
				return nil
			}
			w.write("CREATE TRIGGER no_move BEFORE UPDATE OF library_folder_id ON versions BEGIN SELECT RAISE(ABORT, 'no'); END")
			if disks == "two disks" {
				w.twoDisks(all)
			} else {
				linkFile = func(from, to string) error { _ = all(from, to); return os.Link(from, to) }
				t.Cleanup(func() { linkFile = os.Link })
			}
			w.failed(w.move(1), 1, "no")
			w.whole(w.from, w.to)
			if disks == "two disks" && len(w.copied) != 3 {
				t.Errorf("copies %v, want 3 and none back", w.copied)
			}
			w.write("DROP TRIGGER no_move")
			w.worked(w.move(2))
		})
	}
}

// HolyArrs or the PC went down in the middle. 1.4.14 took each old file away
// at once, so some are only in the new folder; now both names can be there.
// The next move goes on from there.
func TestMoveGoesOnWhereItWasCutOff(t *testing.T) {
	for name, place := range map[string]func(string, string) error{"only the new one": os.Rename, "both": os.Link} {
		for _, over := range [][]int{{0}, {2}, {0, 1, 2}} {
			t.Run(fmt.Sprintf("%s %v", name, over), func(t *testing.T) {
				w := newShow(t)
				for _, i := range over {
					if err := errors.Join(os.MkdirAll(filepath.Dir(w.at(w.to, w.rels[i])), 0o755), place(w.at(w.from, w.rels[i]), w.at(w.to, w.rels[i]))); err != nil {
						t.Fatal(err)
					}
				}
				w.worked(w.move(1))
			})
		}
	}
}

// A title that an older version left split and that still cannot move is whole
// in its old folder again.
func TestMovePutsASplitTitleBackWhenItRefuses(t *testing.T) {
	w := newShow(t)
	if err := errors.Join(os.MkdirAll(filepath.Dir(w.at(w.to, w.rels[0])), 0o755), os.Rename(w.at(w.from, w.rels[0]), w.at(w.to, w.rels[0]))); err != nil {
		t.Fatal(err)
	}
	inWay := w.at(w.to, w.rels[2])
	writeFile(t, inWay, "another file")
	w.failed(w.move(1), 1, "is a different file")
	if onDisk(w.to, w.rels[0]) {
		t.Error("the first episode is still in the new folder")
	}
	if err := os.RemoveAll(w.at(w.to, duneDir)); err != nil { // with the file in the way
		t.Fatal(err)
	}
	w.whole(w.from, w.to)
}

// A scan called some files missing while the title was split. After the move
// the title is looked at again, so they are back at once.
func TestMoveLooksAgainForFilesCalledMissing(t *testing.T) {
	w := newMoveWorld(t, "movie", duneDir+"/Dune cd1.mkv", duneDir+"/Dune cd2.mkv")
	if err := errors.Join(os.MkdirAll(w.at(w.to, duneDir), 0o755), os.Rename(w.at(w.from, w.rels[0]), w.at(w.to, w.rels[0]))); err != nil {
		t.Fatal(err)
	}
	w.write("UPDATE files SET state = 'missing' WHERE relative_path = ?", w.rels[0])
	svc, _, _ := runQueue(t, w.s, nil)
	if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, w.s, 2); js[0].State != "done" || js[1].Kind != KindRescanTitle || js[1].State != "done" {
		t.Fatalf("jobs %+v", js)
	}
	w.whole(w.to, w.from)
	var gone int
	if err := w.s.Read().QueryRow("SELECT count(*) FROM files WHERE state <> 'present'").Scan(&gone); err != nil || gone != 0 {
		t.Errorf("%d files still called missing (%v)", gone, err)
	}
}

// A file at the new place that is not the one the Library knows is never taken
// for it, on no try: neither one of another size, nor one that only looks the
// same from the outside.
func TestMoveNeverTakesAnotherFileForItsOwn(t *testing.T) {
	t.Run("another size, the old one is gone", func(t *testing.T) {
		w := newShow(t)
		if err := os.Remove(w.at(w.from, w.rels[1])); err != nil {
			t.Fatal(err)
		}
		writeFile(t, w.at(w.to, w.rels[1]), "another file")
		w.failed(w.move(1), 1, "was deleted or renamed")
		if !onDisk(w.from, w.rels[0]) || onDisk(w.to, w.rels[0]) {
			t.Error("the first episode moved")
		}
	})
	t.Run("same size, time and ends", func(t *testing.T) {
		w := newMoveWorld(t, "movie", duneDir+"/Dune.mkv")
		from, to := w.at(w.from, w.rels[0]), w.at(w.to, w.rels[0])
		body := make([]byte, 3<<20)
		writeFile(t, from, string(body))
		body[len(body)/2] = 1
		writeFile(t, to, string(body))
		if err := errors.Join(os.Chtimes(from, now, now), os.Chtimes(to, now, now)); err != nil {
			t.Fatal(err)
		}
		w.failed(w.move(1), 5, "is a different file")
		if b, _ := os.ReadFile(from); len(b) != 3<<20 || b[len(b)/2] != 0 {
			t.Error("the old file is gone")
		}
	})
}

// Two Library folders that are one place, such as a pool and one of its disks:
// removing the old files would remove the only ones.
func TestMoveBetweenTwoNamesOfOnePlaceIsRefused(t *testing.T) {
	w := newShow(t)
	if err := os.RemoveAll(w.to.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.from.Path, w.to.Path); err != nil {
		if runtime.GOOS != "windows" {
			t.Skip("no symlinks here:", err)
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", w.to.Path, w.from.Path).CombinedOutput(); err != nil {
			t.Skip("no junction:", string(out))
		}
	}
	if err := importer.MarkFolder(context.Background(), w.s, w.to); err != nil { // as when it is added under both names
		t.Fatal(err)
	}
	w.failed(w.move(1), 1, "are one and the same place")
	for _, rel := range w.rels {
		if b, _ := os.ReadFile(w.at(w.from, rel)); string(b) != "video:"+rel {
			t.Errorf("%s holds %q", rel, b)
		}
	}
}

// What would stop the move halfway is found before a file moves.
func TestMoveLooksAheadBeforeItMoves(t *testing.T) {
	const gib = 1 << 30
	for _, c := range []struct {
		name, want string
		set        func(w *moveWorld)
	}{
		{"another file in the way", "already exists and is a different file", func(w *moveWorld) {
			writeFile(w.t, w.at(w.to, w.rels[2]), "another file")
		}},
		{"a disk too small for all", "not enough free space", func(w *moveWorld) { w.room(900*gib, importer.MinFreeSpace) }},
		{"two disks that are both nearly full", "not enough free space", func(w *moveWorld) { w.room(10<<20, importer.MinFreeSpace) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newShow(t)
			w.twoDisks(nil)
			c.set(w)
			w.failed(w.move(1), 1, c.want)
			if len(w.copied) != 0 {
				t.Errorf("copied %v before it said no", w.copied)
			}
			for _, rel := range w.rels {
				if !onDisk(w.from, rel) {
					t.Errorf("%s left the old folder", rel)
				}
			}
		})
	}
}

// Only what is missing at the new place needs room, to the byte, and nothing
// needs any where a second name will do.
func TestMoveNeedsRoomOnlyForWhatIsMissing(t *testing.T) {
	for name, c := range map[string]struct {
		disks, there int
		short        int64
		want         string
	}{
		"it fits": {2, 1, 0, "done"}, "one byte short": {2, 1, 1, "failed"}, "one disk": {1, 1, 1, "done"},
		"nothing is missing": {2, 3, importer.MinFreeSpace, "done"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newShow(t)
			if c.disks == 2 {
				w.twoDisks(nil)
			}
			need := int64(0)
			for i, rel := range w.rels {
				if i < c.there {
					writeFile(t, w.at(w.to, rel), "video:"+rel) // copied by hand before
				} else {
					need += int64(len("video:" + rel))
				}
			}
			if c.there == len(w.rels) {
				writeFile(t, w.at(w.to, duneDir+"/poster.jpg"), "poster")
			}
			w.room(900<<30, importer.MinFreeSpace+need-c.short)
			j := w.move(1)
			if j.State != c.want {
				t.Fatalf("move %s: %+v", j.State, j.Error)
			}
			if c.want == "done" {
				w.whole(w.to, w.from)
			}
		})
	}
}

// Two mounts of one disk that cannot hold the title twice: each old file goes
// once its copy is complete, and comes back when the move fails. So does a
// title too big for what the new disk reports, with the free-space check off.
func TestMoveWithoutRoomForBothGoesOneByOne(t *testing.T) {
	for name, old := range map[string]int64{"two mounts of one disk": little, "free-space check off": 900 << 30} {
		t.Run(name, func(t *testing.T) {
			w := newShow(t)
			if old > 1<<30 {
				rules := importer.DefaultFileRules()
				rules.SkipFreeSpaceCheck = true
				if err := importer.SaveFileRules(context.Background(), w.s, rules, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			bad := true
			w.twoDisks(func(from, _ string) error {
				if from == w.at(w.from, w.rels[1]) && onDisk(w.from, w.rels[0]) {
					t.Error("the first episode still takes its room in the old folder")
				}
				if from == w.at(w.from, w.rels[2]) && bad {
					return errDisk
				}
				return nil
			})
			w.room(old, little)
			w.failed(w.move(1), 1, errDisk.Error())
			w.whole(w.from, w.to)
			bad = false
			w.worked(w.move(2))
		})
	}
}

// The app stops in the middle: the move ends between two files with nothing
// taken from the old folder, and after the start it goes on without copying
// again what was over.
func TestMoveStopsWithTheAppAndGoesOn(t *testing.T) {
	for _, nth := range []int{1, 3} {
		t.Run(fmt.Sprintf("at file %d", nth), func(t *testing.T) {
			w := newShow(t)
			w.stopAt(nth)
			if len(w.copied) != nth && nth < 3 {
				t.Errorf("%d copies before it stopped, want %d", len(w.copied), nth)
			}
			for _, rel := range w.rels {
				if nth < 3 && !onDisk(w.from, rel) {
					t.Errorf("%s left the old folder", rel)
				}
			}
			w.worked(w.start(1))
			if len(w.copied) != 4 { // three Files and the poster
				t.Errorf("copies %v, want each file once", w.copied)
			}
			w.says("Moved 3 files to Library folder " + w.to.Label)
		})
	}
}

// A move that ends after a restart takes the copies of the try before it away
// too, whether a file fails or it is refused at once. A copy that was there
// before the move is not its own, and stays.
func TestMoveFailsWholeAfterARestart(t *testing.T) {
	bad := func(w *moveWorld) {
		w.twoDisks(func(from, _ string) error {
			if from == w.at(w.from, w.rels[2]) {
				return errDisk
			}
			return nil
		})
	}
	t.Run("a file fails", func(t *testing.T) {
		w := newShow(t)
		w.stopAt(1)
		bad(w)
		w.failed(w.start(1), 2, errDisk.Error())
		w.whole(w.from, w.to)
		w.twoDisks(nil)
		w.worked(w.move(2))
	})
	t.Run("no room any more", func(t *testing.T) {
		w := newShow(t)
		w.stopAt(1)
		w.room(900<<30, importer.MinFreeSpace)
		w.failed(w.start(1), 2, "not enough free space")
		w.whole(w.from, w.to)
		w.room(-1, -1)
		w.worked(w.move(2))
	})
	t.Run("one was copied by hand", func(t *testing.T) {
		w := newShow(t)
		from, to := w.at(w.from, w.rels[0]), w.at(w.to, w.rels[0])
		writeFile(t, to, "video:"+w.rels[0])
		if err := errors.Join(os.Chtimes(from, now, now), os.Chtimes(to, now, now)); err != nil {
			t.Fatal(err)
		}
		w.stopAt(1)
		bad(w)
		w.failed(w.start(1), 2, errDisk.Error())
		if !onDisk(w.to, w.rels[0]) || onDisk(w.to, w.rels[1]) {
			t.Error("want the copy made by hand to stay and the one the move made to go")
		}
		for _, rel := range w.rels {
			if !onDisk(w.from, rel) {
				t.Errorf("%s left the old folder", rel)
			}
		}
	})
}

// The app or the PC goes down at any moment, and a drive may be late when it
// starts again: the move goes on by itself, leaves nothing behind and says once
// what it did.
func TestMoveGoesOnAfterACutOff(t *testing.T) {
	show := []string{duneDir + "/Season 01/e1.mkv", duneDir + "/Season 01/e2.mkv", duneDir + "/Season 02/e1.mkv"}
	for _, c := range []struct {
		name, kind, at string
		rels           []string
	}{
		{"at the only file", "movie", "Dune.mkv", []string{duneDir + "/Dune.mkv"}},
		{"at the only file, flat", "movie", "Dune.mkv", []string{"Dune.mkv"}},
		{"at the last file", "show", "Season 02/e1.mkv", show},
		{"while the old folder is cleared", "show", "poster.jpg", show},
	} {
		for _, late := range []string{"no", "new", "old"} {
			t.Run(c.name+", late drive: "+late, func(t *testing.T) {
				w := newMoveWorld(t, c.kind, c.rels...)
				drive := map[string]*mediafiles.LibraryFolder{"new": &w.to, "old": &w.from}[late]
				w.worked(w.cutOff(c.at, drive, func() {
					if c.at == "poster.jpg" { // an old file it did not get to yet
						w.copyBack(c.rels[1])
					}
				}))
				w.says(fmt.Sprintf("Moved %d files to Library folder %s", len(c.rels), w.to.Label))
				if left, _ := filepath.Glob(filepath.Join(filepath.Dir(w.at(w.to, c.rels[len(c.rels)-1])), ".holyarrs-*")); len(slices.DeleteFunc(left, func(p string) bool { return importer.IsMarker(filepath.Base(p)) })) > 0 {
					t.Errorf("%v stayed in the new folder", left)
				}
			})
		}
	}
}

// A brand-new disk is away, after the PC went down or because it dropped out.
// The Library knows no file on it, only the move that was cut off shows that it
// is away: that one waits for it, and no other goes into its empty folder, also
// once that one has given up.
func TestMoveStaysOutOfAFolderWhoseDriveIsAway(t *testing.T) {
	for _, c := range []struct {
		name, dir string
		drops     bool // while HolyArrs runs
	}{{"the PC went down", duneDir + "/", false}, {"the PC went down, flat", "", false}, {"the disk drops out", duneDir + "/", true}} {
		t.Run(c.name, func(t *testing.T) {
			w := newMoveWorld(t, "movie", c.dir+"Dune.mkv")
			ctx := context.Background()
			next, err := AddMovie(ctx, w.s, flatTMDB.Movies[4], AddOptions{LibraryFolderID: w.from.ID}, nil, now, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			rel := "Arrival.mkv"
			if c.dir != "" {
				rel = "Arrival (2016)/Arrival.mkv"
			}
			putFile(t, w.s, w.from, next, rel, "x", "adopted")
			svc, q, _ := runQueue(t, w.s, nil)
			defer q.Stop()
			press := func(title int64) {
				t.Helper()
				if _, err := svc.Move(ctx, title, w.to.ID, true, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			ends := func(id int64, state, why string) {
				t.Helper()
				var j domain.Job
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
					if err := database.Get(ctx, w.s.Read(), "jobs", id, &j); err != nil {
						t.Fatal(err)
					}
					if j.State == state && j.Error != nil && strings.Contains(j.Error.Message, why) {
						break
					}
				}
				if j.State != state || j.Error == nil || !strings.Contains(j.Error.Message, why) || state == "queued" && time.Until(j.RunAfter) < 30*time.Second {
					t.Fatalf("job %d is %s, want %s with %q, next try %s: %+v", id, j.State, state, why, j.RunAfter, j.Error)
				}
			}
			var plug func()
			w.twoDisks(func(_, to string) error {
				if plug != nil {
					return nil
				}
				press(next)
				writeFile(t, filepath.Join(filepath.Dir(to), ".holyarrs-123456.part"), "half a copy")
				plug = w.unplug(w.to)
				if c.drops {
					return errDisk
				}
				panic("the app went down")
			})
			press(w.id)
			ends(1, "queued", "not mounted")
			ends(2, "queued", "goes on first")
			w.write("UPDATE jobs SET state = 'failed'") // both gave up
			press(next)
			ends(3, "failed", "nothing is in "+w.to.Path)
			plug()
			press(next)
			press(w.id)
			if js := waitJobs(t, w.s, 5); js[3].State != "done" || js[4].State != "done" {
				t.Fatalf("jobs %+v", js)
			}
			w.whole(w.to, w.from)
			if !onDisk(w.to, rel) || onDisk(w.from, rel) {
				t.Error("the next movie is not in the new folder")
			}
		})
	}
}

// A move that was cut off and gave up keeps others out of an empty folder only
// as long as it says something about the drive: any folder in it, a later move
// of the title into it that worked, or a week, and moves go in again.
func TestMoveGoesIntoAnEmptyFolderAgain(t *testing.T) {
	w := newShow(t)
	w.twoDisks(nil)
	gaveUp, _ := json.Marshal(moveNotes{Plan: MovePlan{FromDir: "x"}, ToRoot: w.to.Path}.result())
	back := func() { // the title is in the old folder again, and the new one is empty
		t.Helper()
		w.write("UPDATE versions SET library_folder_id = ? WHERE title_id = ?", w.from.ID, w.id)
		if err := errors.Join(os.RemoveAll(w.from.Path), os.Rename(w.to.Path, w.from.Path), os.Mkdir(w.to.Path, 0o755),
			importer.MarkFolder(context.Background(), w.s, w.to)); err != nil { // the drive itself is there
			t.Fatal(err)
		}
	}
	w.worked(w.move(1))
	back()
	w.write("UPDATE jobs SET state = 'failed', result = ? WHERE id = 1", string(gaveUp))
	w.failed(w.move(2), 1, "nothing is in "+w.to.Path)
	empty := w.to
	third, err := AddFolder(context.Background(), w.s, FolderInput{Path: t.TempDir(), Kind: "show"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	w.to = third
	w.worked(w.move(3)) // elsewhere, which says nothing about this drive
	w.from, w.to = third, empty
	w.failed(w.move(4), 1, "nothing is in "+w.to.Path)
	if err := os.Mkdir(filepath.Join(w.to.Path, "any"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.worked(w.move(5))
	back()
	w.worked(w.move(6)) // the title was moved into it since
	back()
	w.write("UPDATE jobs SET state = 'failed', result = ?, updated_at = ?", string(gaveUp), database.FormatTime(time.Now().AddDate(0, 0, -8)))
	w.worked(w.move(7))
	back()
	w.write("UPDATE jobs SET state = 'failed', result = ?, updated_at = ?", string(gaveUp), database.FormatTime(time.Now()))
	if err := importer.ChooseDrive(context.Background(), w.s, w.to); err != nil {
		t.Fatal(err)
	}
	w.worked(w.move(8)) // a person said this drive is right
}

// A title without files has no folder yet, and a move makes none.
func TestMoveOfATitleWithoutFilesMakesNoFolder(t *testing.T) {
	w := newShow(t)
	w.write("DELETE FROM files")
	if err := os.RemoveAll(w.at(w.from, duneDir)); err != nil {
		t.Fatal(err)
	}
	if j := w.move(1); j.State != "done" {
		t.Fatalf("move %s: %+v", j.State, j.Error)
	}
	if ents, _ := os.ReadDir(w.to.Path); len(ents) != markerFiles(t, w.to.Path) {
		t.Errorf("%v was made in the new folder", ents)
	}
	w.says("Moved 0 files to Library folder " + w.to.Label)
}

// copyBack puts a File into the old folder again, as the copy of the new one.
func (w *moveWorld) copyBack(rel string) {
	w.t.Helper()
	fi, err := os.Stat(w.at(w.to, rel))
	if err != nil {
		w.t.Error(err)
		return
	}
	writeFile(w.t, w.at(w.from, rel), "video:"+rel)
	if err := os.Chtimes(w.at(w.from, rel), fi.ModTime(), fi.ModTime()); err != nil {
		w.t.Error(err)
	}
}

// saved puts the only Job back as the app left it when it went down with these
// notes.
func (w *moveWorld) saved(n moveNotes) {
	w.t.Helper()
	b, err := json.Marshal(n.result())
	if err != nil {
		w.t.Fatal(err)
	}
	w.write("UPDATE jobs SET state = 'running', progress = 0.6, result = ?, attempt = 1", string(b))
}

// A power cut can take the last seconds of the database with it, not what
// happened on the disks: the Library names the old folder again, and that is
// gone. The move goes on at once, it does not wait for a drive.
func TestMoveGoesOnWhenThePowerCutTookTheLibrary(t *testing.T) {
	w := newShow(t)
	writeFile(t, w.at(w.from, "Arrival (2016)/x.mkv"), "another title")
	w.twoDisks(nil)
	w.worked(w.move(1))
	w.write("UPDATE versions SET library_folder_id = ? WHERE title_id = ?", w.from.ID, w.id)
	w.saved(moveNotes{Plan: MovePlan{VersionID: w.version(), FromDir: w.at(w.from, duneDir), ToDir: w.at(w.to, duneDir)}, FromRoot: w.from.Path, ToRoot: w.to.Path})
	w.worked(w.start(1))
}

func (w *moveWorld) version() (id int64) {
	w.t.Helper()
	if err := w.s.Read().QueryRow("SELECT id FROM versions WHERE title_id = ? AND is_main = 1", w.id).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return id
}

// A movie that lies loose in its folder has no folder to clear, only its file.
func TestMoveClearsALooseFileAfterACutOff(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprintf("the new one is its copy %t", same), func(t *testing.T) {
			w := newMoveWorld(t, "movie", "Dune.mkv")
			w.twoDisks(nil)
			w.worked(w.move(1))
			w.copyBack("Dune.mkv")
			if !same {
				writeFile(t, w.at(w.from, "Dune.mkv"), "another movie")
			}
			from, to := w.at(w.from, "Dune.mkv"), w.at(w.to, "Dune.mkv")
			w.saved(moveNotes{Plan: MovePlan{VersionID: w.version(), FromDir: w.from.Path, ToDir: w.to.Path, Steps: []MoveStep{{From: from, To: to}}}, FromRoot: w.from.Path, ToRoot: w.to.Path})
			if j := w.start(1); j.State != "done" {
				t.Fatalf("move %s: %+v", j.State, j.Error)
			}
			if onDisk(w.from, "Dune.mkv") == same {
				t.Errorf("the old file is there: %t", !same)
			}
		})
	}
}

// The ID file HolyArrs wrote goes with the old folder, also when the new one
// has another there, and does not count as left behind.
func TestMoveDoesNotCountItsOwnIDFile(t *testing.T) {
	w := newShow(t)
	writeFile(t, w.at(w.from, duneDir+"/"+plexmatchName), idFileMark)
	writeFile(t, w.at(w.to, duneDir+"/"+plexmatchName), "another program's")
	w.worked(w.move(1))
	w.says("Moved 3 files to Library folder " + w.to.Label)
}

// The old drive goes away in the middle: no file is put into the empty folder
// it was mounted on, and with the drive back the move works.
func TestMoveLeavesAFolderWhoseDriveIsGone(t *testing.T) {
	for _, c := range []struct {
		name, why string
		free      int64
		lies      []string // in the folder the drive was mounted on
		rels      []string
	}{
		{"room for both", "2 copied files stay in", -1, nil, nil},
		{"one by one", "could not be put back", little, nil, nil},
		{"one by one, something lies there", "could not be put back", little, []string{"Another title"}, nil},
		{"flat movie", "1 copied files stay in", -1, nil, []string{"Dune cd1.mkv", "Dune cd2.mkv"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newShow(t)
			if c.rels != nil {
				w = newMoveWorld(t, "movie", c.rels...)
			}
			var plug func()
			w.twoDisks(func(from, _ string) error {
				if from == w.at(w.from, w.rels[len(w.rels)-1]) && plug == nil {
					plug = w.unplug(w.from, c.lies...)
				}
				return nil
			})
			w.room(c.free, c.free)
			w.failed(w.move(1), 1, c.why)
			plug()
			w.worked(w.move(2))
		})
	}
}

// The new drive is not mounted: nothing is put into its empty folder.
func TestMoveWaitsForADriveThatIsNotMounted(t *testing.T) {
	w := newMoveWorld(t, "movie", duneDir+"/Dune.mkv")
	other, err := AddMovie(context.Background(), w.s, flatTMDB.Movies[4], AddOptions{LibraryFolderID: w.to.ID}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, w.s, w.to, other, "Arrival (2016)/x.mkv", "x", "adopted")
	unmount(t, w.to)
	w.failed(w.move(1), 5, "not mounted")
	for _, rel := range w.rels {
		if !onDisk(w.from, rel) || onDisk(w.to, rel) {
			t.Errorf("%s moved", rel)
		}
	}
}

// A new file that is not as big as the old one never stands in for it.
func TestMoveNeverTrustsAShortCopy(t *testing.T) {
	for name, free := range map[string]int64{"room for both": -1, "one by one": little} {
		t.Run(name, func(t *testing.T) {
			w := newShow(t)
			w.twoDisks(nil)
			w.after = func(from string) {
				if from == w.at(w.from, w.rels[1]) {
					if err := os.Truncate(w.at(w.to, w.rels[1]), 5); err != nil {
						t.Error(err)
					}
				}
			}
			w.room(free, free)
			w.failed(w.move(1), 1, "is not complete")
			w.whole(w.from, w.to)
		})
	}
}

// An old file that changes after it was copied is never removed for the copy
// it no longer matches. When another program works on a new file, the move
// goes on and the old one stays.
func TestMoveKeepsAFileThatChangedMeanwhile(t *testing.T) {
	for _, which := range []string{"old", "old, one by one", "new"} {
		t.Run(which, func(t *testing.T) {
			w := newShow(t)
			first := w.at(w.from, w.rels[0])
			if which == "new" {
				first = w.at(w.to, w.rels[0])
			}
			w.twoDisks(func(from, _ string) error {
				if from == w.at(w.from, w.rels[2]) && which != "old, one by one" {
					writeFile(t, first, "another cut")
				}
				return nil
			})
			if which == "old, one by one" {
				w.room(little, little)
				w.after = func(from string) {
					if from == first {
						writeFile(t, first, "another cut")
					}
				}
			}
			j := w.move(1)
			if which != "new" {
				w.failed(j, 1, "changed while it was copied")
				if onDisk(w.to, duneDir) {
					t.Error("copies were left in the new folder")
				}
			} else {
				if j.State != "done" {
					t.Fatalf("move %s: %+v", j.State, j.Error)
				}
				if b, _ := os.ReadFile(w.at(w.from, w.rels[0])); string(b) != "video:"+w.rels[0] {
					t.Errorf("the old file holds %q", b)
				}
				w.says("Moved 3 files to Library folder " + w.to.Label + "; still in the old folder: 1")
			}
			if b, _ := os.ReadFile(first); string(b) != "another cut" {
				t.Errorf("the changed file holds %q", b)
			}
		})
	}
}

// Some pools answer a hard link with a symlink to the old file. Removing the
// old file would leave nothing.
func TestMoveNeverTakesASymlinkForASecondName(t *testing.T) {
	w := newShow(t)
	if err := os.Symlink(w.from.Path, filepath.Join(t.TempDir(), "try")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	linkFile = os.Symlink
	t.Cleanup(func() { linkFile = os.Link })
	w.failed(w.move(1), 5, "is not complete")
	w.whole(w.from, w.to)
}

// Half a copy that was cut off goes before the move looks for room, but not
// while a File is missing: then it may be all that is left of it.
func TestMoveClearsAHalfCopy(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("a File is missing %t", missing), func(t *testing.T) {
			w := newMoveWorld(t, "movie", duneDir+"/Dune cd1.mkv", duneDir+"/Dune cd2.mkv")
			if missing {
				w.write("UPDATE files SET state = 'missing' WHERE relative_path = ?", w.rels[1])
				if err := os.Remove(w.at(w.from, w.rels[1])); err != nil {
					t.Fatal(err)
				}
			}
			half := w.at(w.to, duneDir+"/.holyarrs-123456.part")
			writeFile(t, half, "a copy without its name")
			freeSpace = func(string) int64 {
				if _, err := os.Stat(half); (err == nil) != missing {
					t.Errorf("the half copy is there while it looks for room: %t", err == nil)
				}
				return -1
			}
			t.Cleanup(func() { freeSpace = importer.FreeSpace })
			svc, _, _ := runQueue(t, w.s, nil)
			if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
				t.Fatal(err)
			}
			if j := waitJobs(t, w.s, 1)[0]; j.State != "done" {
				t.Fatalf("move %s: %+v", j.State, j.Error)
			}
			if _, err := os.Stat(half); (err == nil) != missing {
				t.Errorf("the half copy is there after the move: %t", err == nil)
			}
		})
	}
}
