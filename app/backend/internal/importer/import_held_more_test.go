package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The run was stopped after the new film was whole at its place, and there is
// no room for a second one. The retry does not ask for that room: it takes
// the film that is there, and the old copy is an ordinary replaced one.
func TestRetryAsksNoRoomForAFilmAlreadyAtItsPlace(t *testing.T) {
	w, _, oldID := upgradeWorld(t, properName, properName, oldSameName)
	cutShort(t, w, "placed")
	fakeDisk(t, 1)
	imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("retry %+v %v", imp, err)
	}
	var unresolved bool
	_ = w.s.Read().QueryRow("SELECT hold_unresolved FROM files WHERE id = ?", oldID).Scan(&unresolved)
	if sl := slotOf(t, w); sl.FileID == nil || *sl.FileID == oldID || unresolved || movieFile(t, w, oldID).State != "replaced" {
		t.Fatalf("slot %+v, old copy kept for good %v", sl, unresolved)
	}
}

// The new file took the old copy's place, and the size the Library has for the
// old copy is not its size any more. The two are still told apart.
func TestRefusedMovieRetryWithASizeTheLibraryDoesNotKnow(t *testing.T) {
	w, _, oldID := upgradeWorld(t, properName, properName, oldSameName)
	cutShort(t, w, "placed")
	heldSQL(t, w, "UPDATE files SET protected = 1, size = 0 WHERE id = ?", oldID)
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if f := movieFile(t, w, oldID); f.State != "replaced" || !strings.HasPrefix(f.RelativePath, HoldingDir+"/") {
		t.Fatalf("the old copy is recorded as %s %s", f.State, f.RelativePath)
	}
}

// A link counts with the size of the film it leads to. A file at the place
// with the old copy's size, as recorded or as it waits, may be the old copy.
func TestPutBackHeldAtATakenPlace(t *testing.T) {
	for _, c := range []struct {
		name             string
		held, at, record int
		link, stuck      bool
	}{{"links", 100, 2048, 100, true, true}, {"same film by link", 100, 100, 100, true, false}, {"size as recorded", 50, 100, 100, false, false}, {"size as it waits", 100, 100, 7, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			spot, held := filepath.Join(dir, "Dune", "Dune.mkv"), filepath.Join(dir, HoldingDir, "2026-12-24", "Dune", "Dune.mkv")
			for p, size := range map[string]int{spot: c.at, held: c.held} {
				real := p
				if c.link {
					real = filepath.Join(dir, "films", filepath.Base(filepath.Dir(filepath.Dir(p))), "film.mkv")
				}
				write(t, real, size)
				if c.link {
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(real, p); err != nil {
						t.Skip("no links here:", err)
					}
				}
			}
			at, err := putBackHeld(held, spot, mediafiles.File{RelativePath: "Dune/Dune.mkv", Size: int64(c.record)})
			if (err != nil) != c.stuck || (at == held) != c.stuck {
				t.Fatalf("%q %v", at, err)
			}
		})
	}
}
