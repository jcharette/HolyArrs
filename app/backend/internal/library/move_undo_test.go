package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// twoEpisodes is a show with two episodes on disk, and a second show folder.
func twoEpisodes(t *testing.T) (*database.Store, mediafiles.LibraryFolder, mediafiles.LibraryFolder, int64, []string) {
	t.Helper()
	_, s, from, id := renameWorld(t)
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE titles SET kind = 'show' WHERE id = ?", id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE library_folders SET kind = 'show' WHERE id = ?", from.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rels := []string{"Dune - Part Two (2024)/Season 01/e1.mkv", "Dune - Part Two (2024)/Season 01/e2.mkv"}
	for _, rel := range rels {
		putFile(t, s, from, id, rel, "x", "adopted")
	}
	to, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "show"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	return s, from, to, id, rels
}

// A move that fails partway leaves every file in the old Library folder, and
// works once what stopped it is out of the way.
func TestMoveThatFailsPartwayPutsTheFilesBack(t *testing.T) {
	s, from, to, id, rels := twoEpisodes(t)
	ctx := context.Background()
	inWay := filepath.Join(to.Path, filepath.FromSlash(rels[1]))
	if err := os.MkdirAll(filepath.Dir(inWay), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inWay, []byte("something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, _, _ := runQueue(t, s, nil)
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, s, 1); js[0].State != "failed" {
		t.Fatalf("move %+v, want failed", js[0])
	}
	for _, rel := range rels {
		if !onDisk(from, rel) {
			t.Errorf("%s is not back in the old folder", rel)
		}
	}
	if onDisk(to, rels[0]) {
		t.Error("the first episode is still in the new folder")
	}
	if b, _ := os.ReadFile(inWay); string(b) != "something else" {
		t.Fatalf("the file in the way holds %q", b)
	}
	if err := os.Remove(inWay); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Move(ctx, id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, s, 2)
	for _, rel := range rels {
		if !onDisk(to, rel) || onDisk(from, rel) {
			t.Errorf("%s did not move on the second try", rel)
		}
	}
}

// Files already moved go back when the Library cannot be written.
func TestMovePutsTheFilesBackWhenTheLibraryIsNotWritten(t *testing.T) {
	s, from, to, id, rels := twoEpisodes(t)
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TRIGGER no_move BEFORE UPDATE OF library_folder_id ON versions BEGIN SELECT RAISE(ABORT, 'no'); END")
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
	for _, rel := range rels {
		if !onDisk(from, rel) || onDisk(to, rel) {
			t.Errorf("%s is not back in the old folder", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(to.Path, "Dune - Part Two (2024)")); !os.IsNotExist(err) {
		t.Errorf("an empty folder was left in the new Library folder: %v", err)
	}
}

// A file that cannot go back is named, and nothing there is replaced.
func TestUndoMoveNamesAFileItCannotPutBack(t *testing.T) {
	old, now := t.TempDir(), t.TempDir()
	st := MoveStep{From: filepath.Join(old, "M", "a.mkv"), To: filepath.Join(now, "M", "a.mkv")}
	for p, text := range map[string]string{st.From: "new here", st.To: "the movie"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	why := errors.New("disk full")
	err := undoMove(MovePlan{fromRoot: old, toRoot: now, FromDir: filepath.Dir(st.From), ToDir: filepath.Dir(st.To)}, []MoveStep{st}, why)
	if !errors.Is(err, why) || !strings.Contains(err.Error(), st.To) {
		t.Fatalf("got %v", err)
	}
	for p, text := range map[string]string{st.From: "new here", st.To: "the movie"} {
		if b, _ := os.ReadFile(p); string(b) != text {
			t.Errorf("%s holds %q", p, b)
		}
	}
}
