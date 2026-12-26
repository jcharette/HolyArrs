package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// noHardLinks makes every move a rename; before runs ahead of each one and can
// refuse it.
func noHardLinks(t *testing.T, before func(from, to string) error) {
	t.Helper()
	linkFile = func(string, string) error { return errors.New("no hard links here") }
	renameFile = func(from, to string) error {
		if err := before(from, to); err != nil {
			return err
		}
		return importer.RenameNoReplace(from, to)
	}
	copyFile = func(string, string) error { return errDisk }
	t.Cleanup(func() { linkFile, renameFile, copyFile = os.Link, importer.RenameNoReplace, importer.CopyNoReplace })
}

// onceAt runs do the first time a file whose name ends in end is moved.
func onceAt(end string, do func(from, to string)) func(string, string) error {
	done := false
	return func(from, to string) error {
		if !done && strings.HasSuffix(from, end) {
			done = true
			do(from, to)
		}
		return nil
	}
}

// newHeldOnlyWorld is a movie with nothing but a Recently deleted copy. alone
// says no other title is in its Library folder.
func newHeldOnlyWorld(t *testing.T, alone bool) (w *moveWorld, held, sub string) {
	t.Helper()
	w, held, sub = newHeldWorld(t)
	w.write("DELETE FROM files WHERE state = 'present'")
	if err := os.RemoveAll(w.at(w.from, duneDir)); err != nil {
		t.Fatal(err)
	}
	if !alone {
		writeFile(t, w.at(w.from, "Arrival (2016)/Arrival.mkv"), "another title")
	}
	return w, held, sub
}

// edit changes the title's Library folder and returns how the move ended.
func (w *moveWorld) edit() domain.Job {
	w.t.Helper()
	svc, q, _ := runQueue(w.t, w.s, nil)
	defer q.Stop()
	if _, err := svc.Edit(context.Background(), w.id, TitleChange{LibraryFolderID: &w.to.ID}, false, domain.System); err != nil {
		w.t.Fatal(err)
	}
	return waitJobs(w.t, w.s, 1)[0]
}

// keptByCleanUp checks that a copy marked to be kept outlives the clean-up.
func (w *moveWorld) keptByCleanUp(held string) {
	w.t.Helper()
	svc := &Service{Store: w.s, Now: func() time.Time { return now.AddDate(1, 0, 0) }}
	if _, err := svc.CleanHolding(context.Background(), domain.System); err != nil {
		w.t.Fatal(err)
	}
	if !onDisk(w.from, held) && !onDisk(w.to, held) {
		w.t.Error("the clean-up deleted the copy to keep")
	}
}

// When a held copy stops the move, Files that an earlier try or an older
// version moved go back too.
func TestMoveRefusedForAHeldCopyPutsFilesBack(t *testing.T) {
	t.Run("after a cut-off", func(t *testing.T) {
		w, _, sub := newHeldWorld(t)
		noHardLinks(t, onceAt("old.mkv", func(_, to string) {
			writeFile(t, to, "another file")
			panic("the app went down")
		}))
		w.failed(w.move(1), 2, "is a different file")
		w.whole(w.from, w.to)
		if !onDisk(w.from, sub) {
			t.Error("the subtitle left the old folder")
		}
	})
	t.Run("a split title", func(t *testing.T) {
		w, held, _ := newHeldWorld(t)
		if err := errors.Join(os.MkdirAll(w.at(w.to, duneDir), 0o755), os.Rename(w.at(w.from, w.rels[0]), w.at(w.to, w.rels[0]))); err != nil {
			t.Fatal(err)
		}
		writeFile(t, w.at(w.to, held), "another file")
		w.failed(w.move(1), 1, "is a different file")
		w.whole(w.from, w.to)
	})
}

// A move of nothing but held copies that is cut off goes on, or ends with all
// of them back.
func TestMoveOfOnlyHeldCopiesAfterACutOff(t *testing.T) {
	for name, alone := range map[string]bool{"the only title": true, "with others": false} {
		t.Run("goes on, "+name, func(t *testing.T) {
			w, held, sub := newHeldOnlyWorld(t, alone)
			noHardLinks(t, onceAt(".srt", func(_, _ string) { panic("the app went down") }))
			if j := w.edit(); j.State != "done" {
				t.Fatalf("move %s: %+v", j.State, j.Error)
			}
			w.heldIn(w.to, w.from, held, sub)
		})
		t.Run("fails, "+name, func(t *testing.T) {
			w, held, sub := newHeldOnlyWorld(t, alone)
			w.write("UPDATE files SET hold_unresolved = 1")
			down := onceAt(".srt", func(_, _ string) { panic("the app went down") })
			noHardLinks(t, func(from, to string) error {
				_ = down(from, to)
				if strings.HasSuffix(from, ".srt") {
					return errDisk
				}
				return nil
			})
			w.failed(w.edit(), 2, errDisk.Error())
			w.heldIn(w.from, w.to, held, sub)
			w.keptByCleanUp(held)
		})
	}
}

// Recently deleted is opened, which looks for copies that are gone from disk,
// while a move has a copy in the new folder and the Library not yet.
func TestRecentlyDeletedOpenedDuringAMove(t *testing.T) {
	for _, tight := range []bool{false, true} {
		t.Run(map[bool]string{false: "no hard links", true: "one disk, no room for both"}[tight], func(t *testing.T) {
			w, held, sub := newHeldWorld(t)
			w.write("UPDATE files SET hold_unresolved = 1 WHERE state = 'gone'")
			svc, q, _ := runQueue(t, w.s, nil)
			defer q.Stop()
			look := onceAt(".srt", func(_, _ string) {
				if _, err := svc.HeldFiles(context.Background(), 0); err != nil {
					t.Error(err)
				}
			})
			if tight {
				w.twoDisks(look)
				w.room(importer.MinFreeSpace+60, importer.MinFreeSpace+60)
				checkSpace = func(string, int64) error { return nil }
			} else {
				noHardLinks(t, look)
			}
			if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
				t.Fatal(err)
			}
			w.worked(waitJobs(t, w.s, 1)[0])
			w.heldIn(w.to, w.from, held, sub)
			if l, err := svc.HeldFiles(context.Background(), 0); err != nil || len(l) != 1 {
				t.Errorf("%d in Recently deleted after the move, want 1 (%v)", len(l), err)
			}
			w.keptByCleanUp(held)
		})
	}
}

// The power cut took the Library's last write but not the files: the move
// finishes although the title's old folder is gone.
func TestMoveWithAHeldCopyGoesOnWhenThePowerCutTookTheLibrary(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	writeFile(t, w.at(w.from, "Arrival (2016)/Arrival.mkv"), "another title")
	w.twoDisks(nil)
	w.worked(w.move(1))
	w.write("UPDATE versions SET library_folder_id = ? WHERE title_id = ?", w.from.ID, w.id)
	w.saved(moveNotes{Plan: MovePlan{VersionID: w.version(), FromDir: w.at(w.from, duneDir), ToDir: w.at(w.to, duneDir)}, FromRoot: w.from.Path, ToRoot: w.to.Path})
	w.worked(w.start(1))
	w.heldIn(w.to, w.from, held, sub)
}

// The old drive of a flat folder is late and other files lie under it: the move
// waits for the held copy instead of leaving it there.
func TestMoveWaitsForTheDriveOfAHeldCopy(t *testing.T) {
	w := newMoveWorld(t, "movie", "Dune.mkv")
	held, sub := holdOne(t, w.s, w.from, w.id, putFile(t, w.s, w.from, w.id, "old.mkv", "y", "imported"))
	var plug func()
	w.twoDisks(onceAt("old.mkv", func(_, _ string) {
		plug = w.unplug(w.from, "Another title")
		panic("the app went down")
	}))
	svc, q, _ := runQueue(t, w.s, nil)
	defer q.Stop()
	press := func() {
		if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	press()
	waits := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !strings.Contains(waits, "folder is not there"); time.Sleep(10 * time.Millisecond) {
		if err := w.s.Read().QueryRow("SELECT CASE state WHEN 'queued' THEN COALESCE(error, '') ELSE '' END FROM jobs WHERE id = 1").Scan(&waits); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(waits, "folder is not there") {
		t.Fatalf("the move does not wait for the drive: %q", waits)
	}
	plug()
	press()
	w.worked(waitJobs(t, w.s, 1)[0])
	if !onDisk(w.to, held) || !onDisk(w.to, sub) || onDisk(w.from, held) || onDisk(w.from, sub) {
		t.Error("the held copy did not go along")
	}
}

// A video and its subtitles are one File. Another file at the subtitle's new
// place does not make the video there another one's too.
func TestMoveTellsAHeldVideoFromItsSubtitle(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	writeFile(t, w.at(w.to, sub), "wordz") // as long as the subtitle
	noHardLinks(t, onceAt("old.mkv", func(from, to string) {
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.Rename(from, to)); err != nil {
			t.Error(err)
		}
		panic("the app went down")
	}))
	if j := w.move(1); j.State != "failed" {
		t.Fatalf("move %s, want failed", j.State)
	}
	w.whole(w.from, w.to)
	if !onDisk(w.from, held) || !onDisk(w.from, sub) || onDisk(w.to, held) {
		t.Error("the held copy did not go back")
	}
	if b, _ := os.ReadFile(w.at(w.to, sub)); string(b) != "wordz" {
		t.Errorf("the other file holds %q", b)
	}
}
