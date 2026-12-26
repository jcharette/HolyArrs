package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// strayWorld is a title whose move was cut off with its held video in the new
// folder, and then cancelled or failed long ago.
func strayWorld(t *testing.T, state string) (w *moveWorld, svc *Service, held, sub string) {
	t.Helper()
	w, held, sub = newHeldWorld(t)
	w.write("UPDATE files SET hold_unresolved = 1, size = ? WHERE state = 'gone'", len("video:"+heldMovie))
	w.stopAfterVideo(false)
	w.write("UPDATE jobs SET state = ?, updated_at = '2020-01-01T00:00:00Z'", state)
	writeFile(t, w.at(w.to, "Arrival (2016)/Arrival.mkv"), "another title")
	writeFile(t, w.at(w.from, "Alien (1979)/Alien.mkv"), "another title")
	if onDisk(w.from, held) || !onDisk(w.to, held) {
		t.Fatal("the held video is not in the new folder")
	}
	return w, &Service{Store: w.s, Now: func() time.Time { return now.AddDate(1, 0, 0) }}, held, sub
}

func (w *moveWorld) clean(svc *Service) {
	w.t.Helper()
	if _, err := svc.CleanHolding(context.Background(), domain.System); err != nil {
		w.t.Fatal(err)
	}
}

// noRoom makes every disk full.
func noRoom(t *testing.T) {
	checkSpace = func(string, int64) error { return errDisk }
	t.Cleanup(func() { checkSpace = importer.CheckSpace })
}

// However long ago the move ended, the clean-up brings the copy back to where
// the Library looks for it.
func TestCleanUpBringsAStrayHeldCopyHome(t *testing.T) {
	for _, state := range []string{"failed", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			w, svc, held, sub := strayWorld(t, state)
			w.clean(svc)
			w.heldIn(w.from, w.to, held, sub)
			w.listed()
		})
	}
	t.Run("only its subtitle", func(t *testing.T) {
		w, svc, held, sub := strayWorld(t, "failed")
		for from, to := range map[string]string{w.at(w.to, held): w.at(w.from, held), w.at(w.from, sub): w.at(w.to, sub)} {
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
		w.clean(svc)
		w.heldIn(w.from, w.to, held, sub)
	})
	t.Run("nothing is emptied by days", func(t *testing.T) {
		w, svc, held, sub := strayWorld(t, "failed")
		rules := importer.DefaultFileRules()
		rules.HoldingDays = 0
		if err := importer.SaveFileRules(context.Background(), w.s, rules, domain.System); err != nil {
			t.Fatal(err)
		}
		w.clean(svc)
		w.heldIn(w.from, w.to, held, sub)
	})
}

// While its own drive is away the copy stays where it is, its row still names
// it, and the drive's return brings it home.
func TestCleanUpKeepsAStrayHeldCopyWhileItsDriveIsAway(t *testing.T) {
	w, svc, held, sub := strayWorld(t, "failed")
	plug := w.unplug(w.from)
	w.clean(svc)
	if !onDisk(w.to, held) {
		t.Fatal("the clean-up deleted the only copy")
	}
	plug()
	w.listedOrMoving(held)
	w.clean(svc)
	w.heldIn(w.from, w.to, held, sub)
	w.listed()
}

// A drive without room keeps the copy where it is.
func TestCleanUpKeepsAStrayHeldCopyThatCannotGoHome(t *testing.T) {
	t.Run("no room", func(t *testing.T) {
		w, svc, held, _ := strayWorld(t, "failed")
		w.twoDisks(nil)
		noRoom(t)
		w.clean(svc)
		w.clean(svc)
		if !onDisk(w.to, held) || onDisk(w.from, held) {
			t.Error("the copy is not where it was")
		}
	})
	t.Run("an old day of its own folder", func(t *testing.T) {
		w, svc, held, _ := strayWorld(t, "failed")
		w.write("UPDATE files SET hold_unresolved = 0")
		writeFile(t, w.at(w.from, filepath.ToSlash(filepath.Dir(held))+"/other.mkv"), "x")
		w.twoDisks(nil)
		noRoom(t)
		w.clean(svc)
		w.clean(svc)
		w.listedOrMoving(held)
		if !onDisk(w.to, held) {
			t.Error("the clean-up deleted the only copy")
		}
	})
}

// The drive of the new folder is away while Recently deleted is opened: its
// copy is not forgotten.
func TestAStrayHeldCopyIsRememberedWhileTheNewDriveIsAway(t *testing.T) {
	w, svc, held, sub := strayWorld(t, "failed")
	plug := w.unplug(w.to)
	w.listedOrMoving(held)
	w.clean(svc)
	w.listedOrMoving(held)
	plug()
	w.clean(svc)
	w.heldIn(w.from, w.to, held, sub)
	w.listed()
}

// Nothing else is in the old folder, which looks like a drive that is away.
func TestCleanUpBringsAStrayHeldCopyHomeToAnEmptyFolder(t *testing.T) {
	w, held, sub := newHeldOnlyWorld(t, true)
	w.stopAfterVideo(true)
	w.write("UPDATE jobs SET state = 'cancelled', updated_at = '2020-01-01T00:00:00Z'")
	if err := os.Remove(w.at(w.from, sub)); err != nil {
		t.Fatal(err)
	}
	w.clean(&Service{Store: w.s, Now: func() time.Time { return now }})
	if !onDisk(w.from, held) || onDisk(w.to, held) {
		t.Error("the copy did not come home")
	}
	w.listed()
}

// Two Library folders have a file at the same holding place. The one no move
// put there is never taken.
func TestCleanUpNeverTakesAnotherHeldFile(t *testing.T) {
	w, held, sub := newHeldWorld(t)
	writeFile(t, w.at(w.to, held), "another title's")
	writeFile(t, w.at(w.to, sub), "another title's")
	if err := os.RemoveAll(w.at(w.from, importer.HoldingDir)); err != nil {
		t.Fatal(err)
	}
	w.clean(&Service{Store: w.s, Now: func() time.Time { return now }})
	if !onDisk(w.to, held) || !onDisk(w.to, sub) || onDisk(w.from, held) {
		t.Error("another title's held file was moved")
	}
}

// A copy deleted for good leaves no stray, so old days are emptied as before.
func TestCleanUpStillEmptiesOldDays(t *testing.T) {
	w, held, _ := newHeldWorld(t)
	other := importer.HoldingDir + "/" + now.Format("2006-01-02") + "/Arrival (2016)/x.mkv"
	writeFile(t, w.at(w.to, other), "old")
	writeFile(t, w.at(w.to, "Arrival (2016)/Arrival.mkv"), "another title")
	svc := &Service{Store: w.s, Now: func() time.Time { return now.AddDate(1, 0, 0) }}
	w.clean(svc)
	if onDisk(w.to, other) || onDisk(w.from, held) {
		t.Error("an old day is still there")
	}
	if _, err := os.Stat(filepath.Join(w.to.Path, importer.HoldingDir, now.Format("2006-01-02"))); err == nil {
		t.Error("the day folder is still there")
	}
}
