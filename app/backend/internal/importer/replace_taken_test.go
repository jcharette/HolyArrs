package importer

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// takenWorld is a movie whose import stopped because a file HolyArrs did not
// place already has the target name (#1236).
func takenWorld(t *testing.T) (world, string, []byte) {
	t.Helper()
	w := setup(t)
	target := filepath.Join(w.lib, "Dune - Part Two (2024)", "Dune - Part Two (2024) 1080p WEB.mkv")
	old := bytes.Repeat([]byte("old!"), 300)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, old, 0o644); err != nil {
		t.Fatal(err)
	}
	im := &Importer{Store: w.s}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	var sl mediafiles.Slot
	_ = database.Get(context.Background(), w.s.Read(), "slots", w.slotID, &sl)
	if sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !TargetTaken(*sl.LastReason+".") {
		t.Fatalf("slot %s %v", sl.State, sl.LastReason)
	}
	return w, target, old
}

func TestReplaceTakenHoldsTheFileInTheWay(t *testing.T) {
	w, target, old := takenWorld(t)
	ctx := context.Background()
	im := &Importer{Store: w.s}
	r, err := im.ReplaceTaken(ctx, w.slotID, w.dlID, domain.System)
	if err != nil || r.Outcome != "placed" {
		t.Fatalf("replace %+v %v", r, err)
	}
	if got, _ := os.ReadFile(target); bytes.Equal(got, old) || len(got) != 2048 {
		t.Fatalf("the download is not in place: %d bytes", len(got))
	}
	held, _ := database.Select[mediafiles.File](ctx, w.s.Read(), "files", "state = 'replaced'")
	if len(held) != 1 || held[0].Origin != "found" || held[0].VersionID != w.vID {
		t.Fatalf("held rows %+v", held)
	}
	got, err := os.ReadFile(filepath.Join(w.lib, filepath.FromSlash(held[0].RelativePath)))
	if err != nil || !bytes.Equal(got, old) {
		t.Fatalf("the file in the way is not kept in the holding folder: %v", err)
	}
	var sl mediafiles.Slot
	_ = database.Get(ctx, w.s.Read(), "slots", w.slotID, &sl)
	if sl.State != mediafiles.SlotInLibrary || sl.FileID == nil {
		t.Fatalf("slot %+v", sl)
	}
	// A second click finds nothing in the way.
	if r, _ := im.ReplaceTaken(ctx, w.slotID, w.dlID, domain.System); r.Outcome == "placed" {
		t.Fatal("replaced twice")
	}
}

func TestReplaceTakenPutsTheFileBackWhenTheImportFails(t *testing.T) {
	w, target, old := takenWorld(t)
	ctx := context.Background()
	if err := os.Remove(filepath.Join(w.dl, relName+".mkv")); err != nil {
		t.Fatal(err)
	}
	r, err := (&Importer{Store: w.s}).ReplaceTaken(ctx, w.slotID, w.dlID, domain.System)
	if err != nil || r.Outcome == "placed" {
		t.Fatalf("replace %+v %v", r, err)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, old) {
		t.Fatal("the file in the way did not come back")
	}
	if held, _ := database.Select[mediafiles.File](ctx, w.s.Read(), "files", "state = 'replaced'"); len(held) != 0 {
		t.Fatalf("a held row stayed: %+v", held)
	}
}

// The drive goes away after the file in the way was set aside on it: that file
// stays listed, and the clean-up keeps it.
func TestReplaceTakenListsTheFileWhenItsDriveGoesAway(t *testing.T) {
	w, _, old := takenWorld(t)
	ctx := context.Background()
	mark(t, w.s, folderAt(t, w.s, w.lib))
	var mount func()
	im := &Importer{Store: w.s, Ops: Ops{Link: func(from, to string) error {
		mount = unmount(t, w.lib)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.Link(from, to)
	}}}
	r, err := im.ReplaceTaken(ctx, w.slotID, w.dlID, domain.System)
	if err != nil || r.Outcome != "refused" || mount == nil {
		t.Fatalf("replace %+v %v", r, err)
	}
	mount()
	held, err := database.Select[mediafiles.File](ctx, w.s.Read(), "files", "state = 'replaced' AND hold_unresolved = 1")
	if err != nil || len(held) != 1 {
		t.Fatalf("the file in the way is not listed: %+v %v", held, err)
	}
	if got, _ := os.ReadFile(filepath.Join(w.lib, filepath.FromSlash(held[0].RelativePath))); !bytes.Equal(got, old) {
		t.Fatal("the file in the way is not where its row says")
	}
}

func TestReplaceTakenRefusesLookOnlyAndKnownFiles(t *testing.T) {
	w, target, old := takenWorld(t)
	ctx := context.Background()
	im := &Importer{Store: w.s}
	_ = w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE library_folders SET look_only = 1"); return err })
	if r, _ := im.ReplaceTaken(ctx, w.slotID, w.dlID, domain.System); r.Outcome != "refused" {
		t.Fatalf("look-only: %+v", r)
	}
	_ = w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE library_folders SET look_only = 0"); return err })
	f := &mediafiles.File{SlotIDs: []int64{}, VersionID: w.vID, RelativePath: "Dune - Part Two (2024)/Dune - Part Two (2024) 1080p WEB.mkv", Languages: []string{},
		MediaInfo: map[string]any{}, Origin: "found", PlacedBy: "none", Role: "main", State: "present"}
	_ = w.s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "files", f, domain.System); return err })
	if r, _ := im.ReplaceTaken(ctx, w.slotID, w.dlID, domain.System); r.Outcome != "refused" || r.Error != takenKnownWhy {
		t.Fatalf("known: %+v", r)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, old) {
		t.Fatal("a refused replace changed the file")
	}
}
