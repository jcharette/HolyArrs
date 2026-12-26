package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

const heldMovie = "Dune - Part Two (2024)/old.mkv"

// holdOne sends File f, and a subtitle beside it, to today's holding folder
// of lf and returns where both wait.
func holdOne(t *testing.T, s *database.Store, lf mediafiles.LibraryFolder, titleID int64, f mediafiles.File) (string, string) {
	t.Helper()
	ctx := context.Background()
	held := importer.HoldingDir + "/" + now.Format("2006-01-02") + "/" + f.RelativePath
	sub := held + ".en.srt"
	at := filepath.Join(lf.Path, filepath.FromSlash(held))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath)), at); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lf.Path, filepath.FromSlash(sub)), []byte("words"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET state = 'gone', relative_path = ?, updated_at = ? WHERE id = ?", held, database.FormatTime(now), f.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddEvent(ctx, &database.Event{Kind: domain.EventFileHeld, TitleID: &titleID,
		Data: map[string]any{"file_id": f.ID, "from": f.RelativePath, "to": held, "subtitles": []string{sub}}}); err != nil {
		t.Fatal(err)
	}
	return held, sub
}

// Recently deleted copies follow their title to another Library folder: they
// stay listed, and a restore puts them and their subtitles back there.
func TestMoveTakesRecentlyDeletedCopiesAlong(t *testing.T) {
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, from, id, "Dune - Part Two (2024)/new.mkv", "Dune.Part.Two.2024.1080p.WEB-DL", "imported")
	old := putFile(t, s, from, id, heldMovie, "Dune.Part.Two.2024.720p.WEB-DL", "imported")
	held, sub := holdOne(t, s, from, id, old)
	to := addFolder(t, s)
	svc, _, _ := runQueue(t, s, nil)
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, s, 1); js[0].State != "done" || js[0].Result["files"] != float64(1) {
		t.Fatalf("move %+v", js[0])
	}
	if !onDisk(to, held) || !onDisk(to, sub) || onDisk(from, held) || onDisk(from, sub) {
		t.Fatal("the held copy and its subtitle did not move")
	}
	if _, err := os.Stat(filepath.Join(from.Path, importer.HoldingDir)); !os.IsNotExist(err) {
		t.Errorf("an empty holding folder was left behind: %v", err)
	}
	l, err := svc.HeldFiles(ctx, 0)
	if err != nil || len(l) != 1 || l[0].ID != old.ID || l[0].Path != heldMovie {
		t.Fatalf("held %+v %v", l, err)
	}
	res, _, err := svc.RestoreHeld(ctx, []int64{old.ID}, RestoreBoth, domain.System)
	if err != nil || len(res) != 1 || res[0].Result != "restored" {
		t.Fatalf("restore %+v %v", res, err)
	}
	if !onDisk(to, heldMovie) || !onDisk(to, heldMovie+".en.srt") {
		t.Fatal("not restored in the new folder")
	}
}

// A copy marked as one to keep is still kept by the clean-up after a move.
func TestCleanHoldingKeepsAnUnresolvedCopyAfterAMove(t *testing.T) {
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, from, id, "Dune - Part Two (2024)/new.mkv", "x", "imported")
	old := putFile(t, s, from, id, heldMovie, "y", "imported")
	held, _ := holdOne(t, s, from, id, old)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET hold_unresolved = 1 WHERE id = ?", old.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	to := addFolder(t, s)
	svc, _, _ := runQueue(t, s, nil)
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, s, 1)
	svc.Now = func() time.Time { return now.AddDate(1, 0, 0) }
	if n, err := svc.CleanHolding(ctx, domain.System); err != nil || n != 0 {
		t.Fatalf("cleaned %d, %v", n, err)
	}
	if !onDisk(to, held) {
		t.Fatal("the copy to keep was deleted")
	}
}

// A held copy that cannot move stops the move and everything goes back.
func TestMoveStopsWhenAHeldCopyCannotMove(t *testing.T) {
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, from, id, "Dune - Part Two (2024)/new.mkv", "x", "imported")
	old := putFile(t, s, from, id, heldMovie, "y", "imported")
	held, sub := holdOne(t, s, from, id, old)
	to := addFolder(t, s)
	inWay := filepath.Join(to.Path, filepath.FromSlash(sub))
	if err := os.MkdirAll(filepath.Dir(inWay), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inWay, []byte("someone else's"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, _, _ := runQueue(t, s, nil)
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, s, 1); js[0].State != "failed" {
		t.Fatalf("move %+v, want failed", js[0])
	}
	for _, rel := range []string{"Dune - Part Two (2024)/new.mkv", held, sub} {
		if !onDisk(from, rel) {
			t.Errorf("%s is not back", rel)
		}
	}
	if b, _ := os.ReadFile(inWay); string(b) != "someone else's" {
		t.Errorf("the file in the way holds %q", b)
	}
	if l, err := svc.HeldFiles(ctx, 0); err != nil || len(l) != 1 {
		t.Errorf("held %+v %v", l, err)
	}
}

// Changing the Library folder of a title with only Recently deleted copies
// left moves those copies too.
func TestEditFolderTakesRecentlyDeletedCopiesAlong(t *testing.T) {
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	old := putFile(t, s, from, id, heldMovie, "y", "imported")
	held, _ := holdOne(t, s, from, id, old)
	to := addFolder(t, s)
	svc, _, _ := runQueue(t, s, nil)
	res, err := svc.Edit(ctx, id, TitleChange{LibraryFolderID: &to.ID}, false, domain.System)
	if err != nil || res.MoveJobID == nil || res.FolderMoved {
		t.Fatalf("edit %+v %v", res, err)
	}
	if js := waitJobs(t, s, 1); js[0].State != "done" || js[0].Result["dry_run"] != false {
		t.Fatalf("move %+v", js[0])
	}
	if !onDisk(to, held) {
		t.Fatal("the held copy did not move")
	}
	if l, err := svc.HeldFiles(ctx, 0); err != nil || len(l) != 1 {
		t.Fatalf("held %+v %v", l, err)
	}
	vs, err := database.Select[mediafiles.Version](ctx, s.Read(), "versions", "title_id = ? AND is_main = 1", id)
	if err != nil || len(vs) != 1 || vs[0].LibraryFolderID != to.ID {
		t.Fatalf("version %+v %v", vs, err)
	}
}

// A title with no files left still leaves an old Library folder that is gone,
// and another Version's files in a folder both use stay where they are.
func TestEditFolderWithHeldCopiesLeavesTheRestAlone(t *testing.T) {
	t.Run("old folder gone", func(t *testing.T) {
		_, s, from, id := renameWorld(t)
		ctx := context.Background()
		holdOne(t, s, from, id, putFile(t, s, from, id, heldMovie, "y", "imported"))
		to := addFolder(t, s)
		if err := os.RemoveAll(from.Path); err != nil {
			t.Fatal(err)
		}
		svc, _, _ := runQueue(t, s, nil)
		res, err := svc.Edit(ctx, id, TitleChange{LibraryFolderID: &to.ID}, false, domain.System)
		if err != nil || res.MoveJobID != nil || !res.FolderMoved {
			t.Fatalf("edit %+v %v", res, err)
		}
	})
	t.Run("look-only folder", func(t *testing.T) {
		_, s, from, id := renameWorld(t)
		ctx := context.Background()
		held, _ := holdOne(t, s, from, id, putFile(t, s, from, id, heldMovie, "y", "imported"))
		to := addFolder(t, s)
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE library_folders SET look_only = 1 WHERE id = ?", from.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		svc, _, _ := runQueue(t, s, nil)
		res, err := svc.Edit(ctx, id, TitleChange{LibraryFolderID: &to.ID}, false, domain.System)
		if err != nil || res.MoveJobID != nil || !res.FolderMoved || !onDisk(from, held) {
			t.Fatalf("edit %+v %v", res, err)
		}
	})
	t.Run("other files in the folder", func(t *testing.T) {
		_, s, from, id := renameWorld(t)
		ctx := context.Background()
		held, _ := holdOne(t, s, from, id, putFile(t, s, from, id, heldMovie, "y", "imported"))
		other := "Dune - Part Two (2024)/cut.mkv"
		writeFile(t, filepath.Join(from.Path, filepath.FromSlash(other)), "another Version")
		to := addFolder(t, s)
		svc, _, _ := runQueue(t, s, nil)
		if _, err := svc.Edit(ctx, id, TitleChange{LibraryFolderID: &to.ID}, false, domain.System); err != nil {
			t.Fatal(err)
		}
		if js := waitJobs(t, s, 1); js[0].State != "done" {
			t.Fatalf("move %+v", js[0])
		}
		if !onDisk(from, other) || onDisk(to, other) || !onDisk(to, held) {
			t.Fatal("only the held copy may move")
		}
	})
}

// Two copies that would wait at one place are never made into one.
func TestMoveRefusesAHeldPlaceTheLibraryUses(t *testing.T) {
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	kept := putFile(t, s, from, id, "Dune - Part Two (2024)/new.mkv", "x", "imported")
	held, _ := holdOne(t, s, from, id, putFile(t, s, from, id, heldMovie, "y", "imported"))
	to := addFolder(t, s)
	twin := filepath.Join(to.Path, filepath.FromSlash(held))
	b, err := os.ReadFile(filepath.Join(from.Path, filepath.FromSlash(held)))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, twin, string(b))
	main, err := database.Select[mediafiles.Version](ctx, s.Read(), "versions", "id = ?", kept.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { // another Version, in the new folder, holds a file at that place
		vid, err := database.Insert(tx, "versions", &mediafiles.Version{TitleID: id, Label: "Other", PickRulesID: main[0].PickRulesID, LibraryFolderID: to.ID, FolderName: "Other", AudioLanguages: []string{}}, domain.System)
		if err != nil {
			return err
		}
		_, err = database.Insert(tx, "files", &mediafiles.File{SlotIDs: []int64{}, VersionID: vid, RelativePath: held, Size: int64(len(b)), AddedAt: now,
			Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "copy", Role: "main", State: "gone"}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	svc, _, _ := runQueue(t, s, nil)
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, s, 1); js[0].State != "failed" {
		t.Fatalf("move %+v, want failed", js[0])
	}
	if !onDisk(from, held) || !onDisk(to, held) || !onDisk(from, kept.RelativePath) {
		t.Fatal("a file moved or went away")
	}
}
