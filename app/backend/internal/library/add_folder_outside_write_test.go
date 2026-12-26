package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// TestAddMovieListsFolderBeforeWriting: a slow disk must not hold the one
// database writer, so another write goes through while an add lists the
// Library folder, and the add still finds the folder already there.
func TestAddMovieListsFolderBeforeWriting(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	if err := os.MkdirAll(filepath.Join(lf.Path, "Home.Alone.1990"), 0o755); err != nil {
		t.Fatal(err)
	}
	listed := 0
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) FolderList {
		listed++
		wrote := make(chan error, 1)
		go func() { wrote <- s.Write(ctx, func(*sql.Tx) error { return nil }) }()
		select {
		case err := <-wrote:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("the add holds the database writer while it lists the folder")
		}
		return was(root, want)
	}
	m := metadata.Movie{Name: "Home Alone", Year: 1990, IDs: map[string]string{"tmdb": "771"}, CinemaDate: d("1990-11-16")}
	id, err := AddMovie(ctx, s, m, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := s.Read().QueryRow("SELECT folder_name FROM versions WHERE title_id = ? AND is_main = 1", id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if listed != 1 || got != "Home.Alone.1990" {
		t.Fatalf("listed %d times, folder %q", listed, got)
	}
}

// TestFolderListFindTaken: a folder claimed after the disk was listed is
// still skipped, because taken is asked when the folder is picked.
func TestFolderListFindTaken(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Home.Alone.1990"), 0o755); err != nil {
		t.Fatal(err)
	}
	l := ListFolders(root, "Home Alone (1990)")
	f := FolderFacts{Name: "Home Alone", Year: 1990}
	if got := l.Find(f, nil); got != "Home.Alone.1990" {
		t.Fatalf("free: got %q", got)
	}
	if got := l.Find(f, func(n string) bool { return n == "Home.Alone.1990" }); got != "Home Alone (1990)" {
		t.Fatalf("taken: got %q", got)
	}
}
