package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	properName  = "Dune.Part.Two.2024.1080p.WEB.H264.PROPER-HOLYARRS"
	oldSameName = "Dune - Part Two (2024) 1080p WEB" // the name the PROPER gets too
)

// cutShort runs the movie import and stops it at stage, as a crash would.
func cutShort(t *testing.T, w world, stage string) {
	t.Helper()
	crashAt = func(s string) error {
		if s == stage {
			return errors.New("killed")
		}
		return nil
	}
	_, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	crashAt = nil
	if err == nil {
		t.Fatal("no crash")
	}
}

func heldSQL(t *testing.T, w world, q string, args ...any) {
	t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func heldCopies(t *testing.T, w world) []string {
	t.Helper()
	held, err := filepath.Glob(filepath.Join(w.lib, HoldingDir, "*", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return held
}

func movieFile(t *testing.T, w world, id int64) (f mediafiles.File) {
	t.Helper()
	if err := database.Get(context.Background(), w.s.Read(), "files", id, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// checkOldIsBack says the old copy is at its own place, recorded there and
// still the movie's file.
func checkOldIsBack(t *testing.T, w world, oldID int64, name string) {
	t.Helper()
	rel := "Dune - Part Two (2024)/" + name + ".mkv"
	f := movieFile(t, w, oldID)
	if fi, err := os.Stat(filepath.Join(w.lib, filepath.FromSlash(rel))); err != nil || fi.Size() != 100 || f.State != "present" || f.RelativePath != rel {
		t.Fatalf("the old copy is not back: %v, row %s %s", err, f.State, f.RelativePath)
	}
	if held := heldCopies(t, w); len(held) != 0 {
		t.Fatalf("still held: %v", held)
	}
	if sl := slotOf(t, w); sl.FileID == nil || *sl.FileID != oldID {
		t.Fatalf("the slot lost its file: %+v", sl)
	}
}

// A run cut short after it set the old copy aside, then a retry that refuses
// the new file (the old copy was protected meanwhile): the old copy comes
// back, whether the new file would have had its name or another.
func TestRefusedMovieRetryBringsTheOldCopyBack(t *testing.T) {
	for _, c := range []struct{ file, old, stage string }{
		{properName, oldSameName, "held"},
		{"Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "held_late"},
	} {
		t.Run(c.stage, func(t *testing.T) {
			w, _, oldID := upgradeWorld(t, c.file, c.file, c.old)
			cutShort(t, w, c.stage)
			if len(heldCopies(t, w)) != 1 {
				t.Fatal("the crash came before the old copy was set aside")
			}
			heldSQL(t, w, "UPDATE files SET protected = 1 WHERE id = ?", oldID)
			imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
			if err != nil || imp.State != "failed" {
				t.Fatalf("retry %+v %v", imp, err)
			}
			checkOldIsBack(t, w, oldID, c.old)
			if !movieFile(t, w, oldID).Protected {
				t.Fatal("the old copy lost its protection")
			}
		})
	}
}

// The retry turns the Release down (its file is not what the name said):
// that ends the import early, and the old copy comes back first.
func TestRejectedMovieRetryBringsTheOldCopyBack(t *testing.T) {
	w, relID, oldID := upgradeWorld(t, properName, properName, oldSameName)
	cutShort(t, w, "held")
	heldSQL(t, w, "UPDATE releases SET name = ? WHERE id = ?", strings.Replace(properName, "1080p", "2160p", 1), relID)
	imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "rejected" {
		t.Fatalf("retry %+v %v", imp, err)
	}
	checkOldIsBack(t, w, oldID, oldSameName)
}

// A retry while the share is not mounted stops before it looks at the old
// copy. It must not forget where that copy waits: the next retry brings it
// back, or records it as replaced, as if the one between had not run.
func TestRetryOnAnUnmountedShareRemembersTheHeldCopy(t *testing.T) {
	for _, how := range []string{"refused", "placed"} {
		t.Run(how, func(t *testing.T) {
			w, _, oldID := upgradeWorld(t, properName, properName, oldSameName)
			ctx := context.Background()
			cutShort(t, w, "held")
			share := filepath.Join(t.TempDir(), "share")
			if err := os.Rename(w.lib, share); err != nil {
				t.Skip(err)
			}
			if err := os.Mkdir(w.lib, 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System); !errors.Is(err, ErrFolderNotThere) {
				t.Fatalf("unmounted retry: %v", err)
			}
			if err := os.Remove(w.lib); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(share, w.lib); err != nil {
				t.Fatal(err)
			}
			if how == "refused" {
				heldSQL(t, w, "UPDATE files SET protected = 1 WHERE id = ?", oldID)
			}
			imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			if how == "refused" {
				checkOldIsBack(t, w, oldID, oldSameName)
				return
			}
			if f := movieFile(t, w, oldID); imp.State != "done" || f.State != "replaced" || !strings.HasPrefix(f.RelativePath, HoldingDir+"/") {
				t.Fatalf("import %s, old copy recorded as %s %s", imp.State, f.State, f.RelativePath)
			}
		})
	}
}

// The run was cut short after the new file took the old copy's place. The
// refusing retry touches neither file: the old copy is recorded where it
// waits, which also keeps the clean-up from deleting it.
func TestRefusedMovieRetryWithTheOldPlaceTaken(t *testing.T) {
	w, _, oldID := upgradeWorld(t, properName, properName, oldSameName)
	ctx := context.Background()
	cutShort(t, w, "placed")
	heldSQL(t, w, "UPDATE files SET protected = 1 WHERE id = ?", oldID)
	if _, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	spot := filepath.Join(w.lib, "Dune - Part Two (2024)", oldSameName+".mkv")
	if fi, err := os.Stat(spot); err != nil || fi.Size() != 2048 {
		t.Fatalf("the file at the old place changed: %v", err)
	}
	f := movieFile(t, w, oldID)
	if fi, err := os.Stat(filepath.Join(w.lib, filepath.FromSlash(f.RelativePath))); err != nil || fi.Size() != 100 || f.State != "replaced" || !strings.HasPrefix(f.RelativePath, HoldingDir+"/") {
		t.Fatalf("the old copy is not where its row says: %v, %s %s", err, f.State, f.RelativePath)
	}
	var unresolved bool
	_ = w.s.Read().QueryRowContext(ctx, "SELECT hold_unresolved FROM files WHERE id = ?", oldID).Scan(&unresolved)
	if sl := slotOf(t, w); !unresolved || sl.FileID != nil {
		t.Fatalf("kept from the clean-up %v, slot %+v", unresolved, sl)
	}
}

// The old copy is at its place and a second one is held (someone copied it
// back by hand): nothing moves and the record stays.
func TestRefusedMovieRetryLeavesAnOldCopyInPlace(t *testing.T) {
	w, _, oldID := upgradeWorld(t, properName, properName, oldSameName)
	cutShort(t, w, "held")
	spot := filepath.Join(w.lib, "Dune - Part Two (2024)", oldSameName+".mkv")
	write(t, spot, 100)
	heldSQL(t, w, "UPDATE files SET protected = 1 WHERE id = ?", oldID)
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if f := movieFile(t, w, oldID); f.State != "present" || len(heldCopies(t, w)) != 1 {
		t.Fatalf("row %s %s, held %v", f.State, f.RelativePath, heldCopies(t, w))
	}
	if sl := slotOf(t, w); sl.FileID == nil || *sl.FileID != oldID {
		t.Fatalf("slot %+v", sl)
	}
	if fi, err := os.Stat(spot); err != nil || fi.Size() != 100 {
		t.Fatalf("the copy in place changed: %v", err)
	}
}
