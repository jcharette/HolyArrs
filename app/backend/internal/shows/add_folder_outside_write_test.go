package shows

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// TestAddShowListsFolderBeforeWriting: a slow disk must not hold the one
// database writer, so another write goes through while an add lists the
// Library folder, and the add still finds the folder already there.
func TestAddShowListsFolderBeforeWriting(t *testing.T) {
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	if err := os.MkdirAll(filepath.Join(lf.Path, "Lab.Show.2025"), 0o755); err != nil {
		t.Fatal(err)
	}
	listed := 0
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) library.FolderList {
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
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := s.Read().QueryRow("SELECT folder_name FROM versions WHERE title_id = ? AND is_main = 1", id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if listed != 1 || got != "Lab.Show.2025" {
		t.Fatalf("listed %d times, folder %q", listed, got)
	}
}
