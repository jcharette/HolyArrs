package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// twoFolderWorld is a movie with one Version in the first folder and one in
// a second folder, as on a share of its own. Another file in the first folder
// keeps that one from looking unmounted.
func twoFolderWorld(t *testing.T) (*Service, *database.Store, mediafiles.LibraryFolder, mediafiles.LibraryFolder, int64) {
	t.Helper()
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	writeFile(t, filepath.Join(lf.Path, "Heat", "Heat.mkv"), "video")
	other := addFolder(t, s)
	v, err := AddVersion(ctx, s, id, VersionInput{Label: "4K", LibraryFolderID: other.ID}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	rel := "Dune/Dune 2160p.mkv"
	writeFile(t, filepath.Join(other.Path, filepath.FromSlash(rel)), "video")
	f := mediafiles.File{SlotIDs: []int64{}, VersionID: v.ID, RelativePath: rel, Size: 5, AddedAt: now, Languages: []string{},
		MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "files", &f, domain.System); return err }); err != nil {
		t.Fatal(err)
	}
	return svc, s, lf, other, id
}

func titleState(t *testing.T, s *database.Store, id int64) (state string) {
	t.Helper()
	if err := s.Read().QueryRow("SELECT state FROM titles WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

// A title whose other Version is on a share that is not mounted stays: its
// mount point is there and empty, or holds only HolyArrs's own folders, or
// its file was marked missing before. Confirming that the checked folder is
// mounted says nothing about the other one.
func TestDiskCheckKeepsTitleWithAVersionOnAnUnmountedShare(t *testing.T) {
	for _, c := range []struct {
		name             string
		holding, missing bool
	}{{name: "empty"}, {name: "own folders only", holding: true}, {name: "marked missing", missing: true}} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, lf, other, id := twoFolderWorld(t)
			ctx := context.Background()
			if err := os.RemoveAll(filepath.Join(lf.Path, "Dune")); err != nil {
				t.Fatal(err)
			}
			share := filepath.Join(t.TempDir(), "share")
			if err := os.Rename(other.Path, share); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(other.Path, 0o755); err != nil {
				t.Fatal(err)
			}
			if c.holding {
				if err := os.MkdirAll(filepath.Join(other.Path, importer.HoldingDir, "2026-10-01"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if c.missing {
				runSQL(t, s, "UPDATE files SET state = 'missing' WHERE relative_path LIKE '%2160p%'")
			}
			r, err := svc.CheckDisk(ctx, lf.ID)
			if err != nil || r.GoneN != 1 || r.TitlesN != 0 {
				t.Fatalf("report %+v %v", r, err)
			}
			for _, mounted := range []bool{false, true} {
				res, err := svc.FixDisk(ctx, lf.ID, DiskFix{Remove: []int64{id}, Mounted: mounted}, domain.System)
				if err != nil || res.Removed != 0 || res.Skipped != 1 || titleState(t, s, id) == "removed" {
					t.Fatalf("mounted %v: %+v %v, title %s", mounted, res, err, titleState(t, s, id))
				}
			}

			// The share is back and its copy really is gone: now it may go.
			if err := os.RemoveAll(other.Path); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(share, other.Path); err != nil {
				t.Fatal(err)
			}
			if r, err := svc.CheckDisk(ctx, lf.ID); err != nil || r.TitlesN != 0 {
				t.Fatalf("copy on the mounted share: %+v %v", r, err)
			}
			if err := os.Remove(filepath.Join(other.Path, "Dune", "Dune 2160p.mkv")); err != nil {
				t.Fatal(err)
			}
			knownFileIn(t, s, other, "Heat/Heat 2160p.mkv")
			res, err := svc.FixDisk(ctx, lf.ID, DiskFix{Remove: []int64{id}}, domain.System)
			if err != nil || res.Removed != 1 {
				t.Fatalf("both copies gone: %+v %v", res, err)
			}
		})
	}
}

// The checked folder with nothing in it but HolyArrs's own folders looks
// unmounted too, even with one known file, and needs the owner's word.
func TestDiskCheckOwnFoldersOnlyNeedsMounted(t *testing.T) {
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	if err := os.RemoveAll(filepath.Join(lf.Path, "Dune")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lf.Path, importer.HoldingDir), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := svc.CheckDisk(ctx, lf.ID)
	if err != nil || !r.Empty || r.TitlesN != 1 {
		t.Fatalf("report %+v %v", r, err)
	}
	fix := DiskFix{Remove: []int64{id}}
	if _, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); !errors.Is(err, ErrNotMounted) || titleState(t, s, id) == "removed" {
		t.Fatalf("unconfirmed: %v", err)
	}
	fix.Mounted = true
	if res, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); err != nil || res.Removed != 1 {
		t.Fatalf("confirmed: %+v %v", res, err)
	}
}
