package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// newHeldWorld is a movie with one File and one Recently deleted copy with its
// subtitle, and an empty Library folder to move it to.
func newHeldWorld(t *testing.T) (w *moveWorld, held, sub string) {
	t.Helper()
	w = newMoveWorld(t, "movie", duneDir+"/new.mkv")
	held, sub = holdOne(t, w.s, w.from, w.id, putFile(t, w.s, w.from, w.id, heldMovie, "y", "imported"))
	return w, held, sub
}

// heldIn checks that the held copy and its subtitle wait in one Library folder
// only, and that the other one keeps no holding folder.
func (w *moveWorld) heldIn(in, notIn mediafiles.LibraryFolder, held, sub string) {
	w.t.Helper()
	for rel, want := range map[string]string{held: "video:" + heldMovie, sub: "words"} {
		if b, _ := os.ReadFile(w.at(in, rel)); string(b) != want {
			w.t.Errorf("%s holds %q in the folder it belongs in", rel, b)
		}
	}
	if _, err := os.Lstat(w.at(notIn, importer.HoldingDir)); err == nil {
		w.t.Error("the other Library folder still has a holding folder")
	}
}

// copyBackHeld puts a held copy into the old folder again, as the copy of the
// new one.
func (w *moveWorld) copyBackHeld(held string) {
	w.t.Helper()
	fi, err := os.Stat(w.at(w.to, held))
	if err != nil {
		w.t.Error(err)
		return
	}
	writeFile(w.t, w.at(w.from, held), "video:"+heldMovie)
	if err := os.Chtimes(w.at(w.from, held), fi.ModTime(), fi.ModTime()); err != nil {
		w.t.Error(err)
	}
}

// The app goes down at any moment of a move with a held copy, and a drive may
// be late: the move goes on by itself and takes the copy along.
func TestMoveWithAHeldCopyGoesOnAfterACutOff(t *testing.T) {
	for _, at := range []string{"new.mkv", "old.mkv", "old.mkv.en.srt", "poster.jpg"} {
		for _, late := range []string{"no", "new", "old"} {
			t.Run(at+", late drive: "+late, func(t *testing.T) {
				w, held, sub := newHeldWorld(t)
				drive := map[string]*mediafiles.LibraryFolder{"new": &w.to, "old": &w.from}[late]
				w.worked(w.cutOff(at, drive, func() {
					if at == "poster.jpg" { // an old copy it did not get to yet
						w.copyBackHeld(held)
					}
				}))
				w.heldIn(w.to, w.from, held, sub)
			})
		}
	}
}

// A move that ends after a restart takes the held copies of the try before it
// away too, and it works once the reason is gone.
func TestMoveWithAHeldCopyFailsWholeAfterARestart(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	w.stopAt(2)
	if !onDisk(w.to, held) {
		t.Fatal("the held copy was not placed before the stop")
	}
	w.twoDisks(func(from, _ string) error {
		if strings.HasSuffix(from, ".srt") {
			return errDisk
		}
		return nil
	})
	w.failed(w.start(1), 2, errDisk.Error())
	w.whole(w.from, w.to)
	w.heldIn(w.from, w.to, held, sub)
	w.twoDisks(nil)
	w.worked(w.move(2))
	w.heldIn(w.to, w.from, held, sub)
}

// On a disk without hard links a held copy is renamed. When the app goes down
// after that and the next try fails, the copy goes back.
func TestMoveBringsARenamedHeldCopyBackAfterACutOff(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	down := false
	linkFile = func(string, string) error { return errors.New("no hard links here") }
	renameFile = func(from, to string) error {
		if strings.HasSuffix(from, ".srt") {
			if !down {
				down = true
				panic("the app went down")
			}
			return errDisk
		}
		return importer.RenameNoReplace(from, to)
	}
	copyFile = func(string, string) error { return errDisk }
	t.Cleanup(func() { linkFile, renameFile, copyFile = os.Link, importer.RenameNoReplace, importer.CopyNoReplace })
	w.failed(w.move(1), 2, errDisk.Error())
	w.whole(w.from, w.to)
	w.heldIn(w.from, w.to, held, sub)
}

// A held copy that is gone from disk does not stop the move, and one that
// meets another file does before anything moves.
func TestMoveLooksAtHeldCopiesFirst(t *testing.T) {
	t.Run("gone from disk", func(t *testing.T) {
		w, held, sub := newHeldWorld(t)
		if err := os.Remove(w.at(w.from, held)); err != nil {
			t.Fatal(err)
		}
		w.worked(w.move(1))
		if onDisk(w.to, held) || !onDisk(w.to, sub) || onDisk(w.from, sub) {
			t.Error("want only the subtitle to go along")
		}
	})
	t.Run("another file in the way", func(t *testing.T) {
		w, held, _ := newHeldWorld(t)
		writeFile(t, w.at(w.to, held), "another file")
		w.twoDisks(nil)
		w.failed(w.move(1), 1, "is a different file")
		if len(w.copied) > 0 {
			t.Errorf("%v was copied first", w.copied)
		}
		w.whole(w.from, w.to)
		if b, _ := os.ReadFile(w.at(w.to, held)); string(b) != "another file" {
			t.Errorf("the file in the way holds %q", b)
		}
	})
	t.Run("no room for it", func(t *testing.T) {
		w, held, sub := newHeldWorld(t)
		w.twoDisks(nil)
		w.room(900<<30, importer.MinFreeSpace+int64(len("video:"+w.rels[0])))
		w.failed(w.move(1), 1, "not enough free space")
		if len(w.copied) > 0 {
			t.Errorf("%v was copied first", w.copied)
		}
		w.whole(w.from, w.to)
		w.heldIn(w.from, w.to, held, sub)
	})
	t.Run("a link", func(t *testing.T) {
		w, held, _ := newHeldWorld(t)
		target := filepath.Join(t.TempDir(), "real.mkv")
		writeFile(t, target, "video:"+heldMovie)
		if err := os.Remove(w.at(w.from, held)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, w.at(w.from, held)); err != nil {
			t.Skip("no symlinks here:", err)
		}
		w.worked(w.move(1))
		if to, err := os.Readlink(w.at(w.to, held)); err != nil || to != target || onDisk(w.from, held) {
			t.Errorf("the link points to %q (%v)", to, err)
		}
	})
}
