package library

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// TestAddMovieListsFolderBeforeFileLock: while an add lists a slow Library
// folder, an import or another add can take the file lock.
func TestAddMovieListsFolderBeforeFileLock(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	addFolder(t, s)
	listed := 0
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) FolderList {
		listed++
		wait, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		unlock, err := s.LockFilesCtx(wait)
		if err != nil {
			t.Error("the add holds the file lock while it lists the folder")
		} else {
			unlock()
		}
		return was(root, want)
	}
	if _, err := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System); err != nil || listed != 1 {
		t.Fatalf("listed %d times, err %v", listed, err)
	}
}

// TestAddMovieRefusedWithoutListing: a movie already in the Library or on
// the Never-add list is refused at once, without waiting for the disk.
func TestAddMovieRefusedWithoutListing(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	addFolder(t, s)
	id, err := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	execAll(t, s, `INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, source_ids, name) VALUES ('t','{}','t','{}','movie','{"tmdb":"900001"}','x')`)
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) FolderList {
		t.Errorf("listed the folder for %s", want)
		return was(root, want)
	}
	var dup *AlreadyAddedError
	if _, err := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System); !errors.As(err, &dup) || dup.TitleID != id {
		t.Fatalf("already added: %v", err)
	}
	if _, err := AddMovie(ctx, s, future, AddOptions{}, nil, now, domain.System); !errors.Is(err, ErrNeverAdd) {
		t.Fatalf("never add: %v", err)
	}
}
