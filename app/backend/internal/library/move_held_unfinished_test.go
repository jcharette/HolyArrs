package library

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
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// stopAfterVideo moves the title and stops the app right after the held video
// was renamed; its subtitle is not over yet.
func (w *moveWorld) stopAfterVideo(edit bool) {
	w.t.Helper()
	var q *jobs.Queue
	ready, stopped := make(chan struct{}), make(chan struct{})
	noHardLinks(w.t, onceAt("old.mkv", func(_, _ string) {
		<-ready
		go func() { q.Stop(); close(stopped) }()
		time.Sleep(200 * time.Millisecond) // the Job's context ends at once, Stop waits for the Job
	}))
	svc, queue, _ := runQueue(w.t, w.s, nil)
	q = queue
	var err error
	if edit {
		_, err = svc.Edit(context.Background(), w.id, TitleChange{LibraryFolderID: &w.to.ID}, false, domain.System)
	} else {
		_, err = svc.Move(context.Background(), w.id, w.to.ID, true, domain.System)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	close(ready)
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		w.t.Fatal("the app did not stop")
	}
}

// done checks that a move worked, without a look at the title's files.
func (w *moveWorld) done(j domain.Job) {
	w.t.Helper()
	if j.State != "done" {
		w.t.Fatalf("move %s: %+v", j.State, j.Error)
	}
}

// listed checks that Recently deleted has the held copy.
func (w *moveWorld) listed() {
	w.t.Helper()
	svc := &Service{Store: w.s, Now: func() time.Time { return now }}
	if l, err := svc.HeldFiles(context.Background(), 0); err != nil || len(l) != 1 {
		w.t.Errorf("%d in Recently deleted, want 1 (%v)", len(l), err)
	}
}

// The clean-up gets its turn before a move that was cut off goes on. The copy
// is in the new folder then, where the Library knows nothing of it yet.
func TestCleanUpLeavesWhatAMovePutInAFolder(t *testing.T) {
	for _, only := range []bool{false, true} {
		t.Run(map[bool]string{false: "with files", true: "only a held copy"}[only], func(t *testing.T) {
			w, held, sub := newHeldWorld(t)
			if only {
				w, held, sub = newHeldOnlyWorld(t, false)
			}
			w.write("UPDATE files SET hold_unresolved = 1 WHERE state = 'gone'")
			w.stopAfterVideo(only)
			writeFile(t, w.at(w.to, "Arrival (2016)/Arrival.mkv"), "another title")
			w.keptByCleanUp(held)
			w.done(w.start(1))
			w.heldIn(w.to, w.from, held, sub)
			w.listed()
		})
	}
}

// A move that was cut off is cancelled and Recently deleted is opened. Moving
// the title again still takes the copy along.
func TestMoveAgainAfterACancelledOneKeepsTheHeldCopy(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	w.stopAfterVideo(false)
	w.write("UPDATE jobs SET state = 'cancelled'")
	svc := &Service{Store: w.s, Now: func() time.Time { return now }}
	if _, err := svc.HeldFiles(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	svc, q, _ := runQueue(t, w.s, nil)
	defer q.Stop()
	if _, err := svc.Move(context.Background(), w.id, w.to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	state := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && state != "done" && state != "failed"; time.Sleep(10 * time.Millisecond) {
		if err := w.s.Read().QueryRow("SELECT state FROM jobs WHERE id = 2").Scan(&state); err != nil {
			t.Fatal(err)
		}
	}
	if state != "done" {
		t.Fatalf("second move %s", state)
	}
	w.whole(w.to, w.from)
	w.heldIn(w.to, w.from, held, sub)
	w.listed()
}

// One disk behind two mounts: the old one drops out, so a copy cannot go back.
// It is not taken for a deleted one, and the next move finds it.
func TestMoveRemembersAHeldCopyThatCannotGoBack(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	w.write("UPDATE files SET hold_unresolved = 1 WHERE state = 'gone'")
	writeFile(t, w.at(w.from, "Arrival (2016)/Arrival.mkv"), "another title")
	var plug func()
	w.twoDisks(onceAt(".srt", func(_, _ string) { plug = w.unplug(w.from) }))
	w.room(importer.MinFreeSpace+60, importer.MinFreeSpace+60)
	checkSpace = func(string, int64) error { return nil }
	w.failed(w.move(1), 1, "could not be put back")
	plug()
	w.listedOrMoving(held)
	w.worked(w.move(2))
	w.heldIn(w.to, w.from, held, sub)
	w.listed()
	w.keptByCleanUp(held)
}

// listedOrMoving opens Recently deleted and checks that the row still names the
// held copy, listed or not.
func (w *moveWorld) listedOrMoving(held string) {
	w.t.Helper()
	svc := &Service{Store: w.s, Now: func() time.Time { return now }}
	if _, err := svc.HeldFiles(context.Background(), 0); err != nil {
		w.t.Fatal(err)
	}
	var n int
	if err := w.s.Read().QueryRow("SELECT count(*) FROM files WHERE relative_path = ?", held).Scan(&n); err != nil || n != 1 {
		w.t.Errorf("%d rows name the held copy (%v)", n, err)
	}
}

// Another Version has a copy at the same place in the new folder. A refusal
// never takes that one for a file of this move.
func TestMoveLeavesTheHeldCopyOfAnotherVersion(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	if err := errors.Join(os.Remove(w.at(w.from, held)), os.Remove(w.at(w.from, sub))); err != nil {
		t.Fatal(err)
	}
	const other = "the other Version's"
	writeFile(t, w.at(w.to, held), other)
	main, err := database.Select[mediafiles.Version](context.Background(), w.s.Read(), "versions", "title_id = ?", w.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		vid, err := database.Insert(tx, "versions", &mediafiles.Version{TitleID: w.id, Label: "Other", PickRulesID: main[0].PickRulesID, LibraryFolderID: w.to.ID, FolderName: "Other", AudioLanguages: []string{}}, domain.System)
		if err != nil {
			return err
		}
		_, err = database.Insert(tx, "files", &mediafiles.File{SlotIDs: []int64{}, VersionID: vid, RelativePath: held, Size: int64(len(other)), AddedAt: now,
			Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "copy", Role: "main", State: "gone"}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	noHardLinks(t, onceAt("new.mkv", func(_, _ string) { panic("the app went down") }))
	w.done(w.move(1))
	if b, _ := os.ReadFile(w.at(w.to, held)); string(b) != other || onDisk(w.from, held) {
		t.Errorf("the other Version's copy holds %q", b)
	}
}

// A move of only held copies does not wait for an old folder that nobody will
// make again.
func TestMoveOfOnlyHeldCopiesDoesNotWaitForNothing(t *testing.T) {
	t.Run("the power cut took the Library", func(t *testing.T) {
		w, held, sub := newHeldOnlyWorld(t, false)
		w.twoDisks(nil)
		notes := ""
		w.after = func(string) {
			if err := w.s.Read().QueryRow("SELECT result FROM jobs").Scan(&notes); err != nil {
				t.Error(err)
			}
		}
		w.done(w.edit())
		w.write("UPDATE versions SET library_folder_id = ? WHERE title_id = ?", w.from.ID, w.id)
		w.write("UPDATE jobs SET state = 'running', attempt = 1, result = ?", notes)
		w.done(w.start(1))
		w.heldIn(w.to, w.from, held, sub)
	})
	t.Run("the copy was deleted meanwhile", func(t *testing.T) {
		w, held, _ := newHeldOnlyWorld(t, false)
		w.stopAfterVideo(true)
		if err := os.Rename(w.at(w.to, held), w.at(w.from, held)); err != nil { // as if it had not got to it yet
			t.Fatal(err)
		}
		var id int64
		if err := w.s.Read().QueryRow("SELECT id FROM files").Scan(&id); err != nil {
			t.Fatal(err)
		}
		svc := &Service{Store: w.s, Now: func() time.Time { return now }}
		if _, err := svc.DeleteHeld(context.Background(), []int64{id}, domain.System); err != nil {
			t.Fatal(err)
		}
		w.done(w.start(1))
	})
	t.Run("every copy is gone from disk", func(t *testing.T) {
		w, _, _ := newHeldOnlyWorld(t, true)
		if err := os.RemoveAll(w.at(w.from, importer.HoldingDir)); err != nil {
			t.Fatal(err)
		}
		w.done(w.move(1))
	})
}

// The app stops while the old folder is cleared of held copies.
func TestMoveOfOnlyHeldCopiesClearsAfterACutOff(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "from Edit", true: "by hand"}[manual], func(t *testing.T) {
			w, held, sub := newHeldOnlyWorld(t, true)
			w.twoDisks(nil)
			if manual {
				w.done(w.move(1))
			} else {
				w.done(w.edit())
			}
			w.copyBackHeld(held)
			var steps []MoveStep
			for _, rel := range []string{held, sub} {
				steps = append(steps, MoveStep{From: w.at(w.from, rel), To: w.at(w.to, rel)})
			}
			w.saved(moveNotes{Plan: MovePlan{VersionID: w.version(), FromDir: w.at(w.from, duneDir), ToDir: w.at(w.to, duneDir)},
				FromRoot: w.from.Path, ToRoot: w.to.Path, Held: steps, Made: filepath.Dir(w.at(w.to, held)), Over: true})
			w.done(w.start(1))
			w.heldIn(w.to, w.from, held, sub)
		})
	}
}

// A held link that an earlier try moved goes back as the link.
func TestMoveBringsAHeldLinkBack(t *testing.T) {
	w, held, _ := newHeldWorld(t)
	target := filepath.Join(t.TempDir(), "real.mkv")
	writeFile(t, target, "video:"+heldMovie)
	if err := os.Remove(w.at(w.from, held)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, w.at(w.from, held)); err != nil {
		t.Skip("no symlinks here:", err)
	}
	down := onceAt(".srt", func(_, _ string) { panic("the app went down") })
	noHardLinks(t, func(from, to string) error {
		_ = down(from, to)
		if strings.HasSuffix(from, ".srt") {
			return errDisk
		}
		return nil
	})
	w.failed(w.move(1), 2, errDisk.Error())
	w.whole(w.from, w.to)
	if to, err := os.Readlink(w.at(w.from, held)); err != nil || to != target {
		t.Errorf("the link points to %q (%v)", to, err)
	}
}

// Files came in between Edit, which asks for no OK when a title has none, and
// its Job: nothing moves.
func TestMoveOfOnlyHeldCopiesLeavesNewFiles(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	svc := &Service{Store: w.s, Queue: q, Now: func() time.Time { return now }}
	svc.Register(q)
	if _, _, err := q.Enqueue(context.Background(), KindMoveTitle, &domain.Subject{Type: "title", ID: w.id},
		map[string]any{"library_folder_id": w.to.ID, "apply": true, "held_only": true}, moveKey(w.id, true), domain.System); err != nil {
		t.Fatal(err)
	}
	if err := q.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()
	w.failed(waitJobs(t, w.s, 1)[0], 1, "got files after")
	w.whole(w.from, w.to)
	w.heldIn(w.from, w.to, held, sub)
}
