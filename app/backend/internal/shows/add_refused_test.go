package shows

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// TestAddShowRefusedWithoutListing: a show already in the Library or on the
// Never-add list is refused at once, without waiting for the disk.
func TestAddShowRefusedWithoutListing(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	addShowFolder(t, s)
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	never := labShow("tmdb", "900")
	never.IDs = map[string]string{"tmdb": "900"}
	tmdb.set(never, "tmdb:900")
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, source_ids, name) VALUES ('t','{}','t','{}','show','{"tmdb":"900"}','x')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) library.FolderList {
		t.Errorf("listed the folder for %s", want)
		return was(root, want)
	}
	var dup *ShowAlreadyAddedError
	if _, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System); !errors.As(err, &dup) || dup.TitleID != id {
		t.Fatalf("already added: %v", err)
	}
	if _, _, err := svc.AddShow(ctx, "tmdb:900", ShowAddOptions{}, domain.System); !errors.Is(err, ErrShowNeverAdd) {
		t.Fatalf("never add: %v", err)
	}
}
