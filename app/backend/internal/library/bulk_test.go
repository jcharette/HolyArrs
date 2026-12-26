package library

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// bulkMovie adds a movie whose one file is adopted and size bytes long.
func bulkMovie(t *testing.T, svc *Service, lf mediafiles.LibraryFolder, m metadata.Movie, size int) (int64, mediafiles.Version) {
	t.Helper()
	ctx := context.Background()
	id, err := AddMovie(ctx, svc.Store, m, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	v := versionsOf(t, svc.Store, id)[0]
	rel := v.FolderName + "/movie.mkv"
	p := filepath.Join(lf.Path, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdoptMovieCopy(ctx, id, v.ID, CopyAdoption{RelativePath: rel}, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET size = ? WHERE version_id = ?", size, v.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id, v
}

// TestRemoveManyTotals: deleting several titles with their files adds up
// every title's plan; a title with a protected copy stays whole while the
// others go to the holding folder.
func TestRemoveManyTotals(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	a, vA := bulkMovie(t, svc, lf, dune, 1000)
	b, vB := bulkMovie(t, svc, lf, future, 500)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET protected = 1 WHERE version_id = ?", vB.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c := RemoveChoice{DeleteFiles: true, AcknowledgeProtection: true}
	p, err := svc.RemoveMany(ctx, []int64{a, b, a, 999999}, c, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if p.Files != 1 || p.Bytes != 1000 || len(p.Protected) != 1 || p.Protected[0] != future.Name || p.Applied != 0 || len(p.Failed) != 1 {
		t.Fatalf("preview = files %d bytes %d protected %v applied %d failed %v; want 1, 1000, [%s], 0, one unknown id",
			p.Files, p.Bytes, p.Protected, p.Applied, p.Failed, future.Name)
	}
	if p.HoldingDays != 7 || p.DeleteAtOnce {
		t.Errorf("holding %d days, at once %v; want 7 and false", p.HoldingDays, p.DeleteAtOnce)
	}
	if got := countRows(t, s, "titles WHERE state = 'removed'"); got != 0 {
		t.Fatalf("a preview removed %d titles", got)
	}
	p, err = svc.RemoveMany(ctx, []int64{a, b}, c, true, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if p.Applied != 1 || p.Files != 1 {
		t.Fatalf("applied %d titles, %d files; want 1 and 1", p.Applied, p.Files)
	}
	var stateA, stateB string
	_ = s.Read().QueryRow("SELECT state FROM titles WHERE id = ?", a).Scan(&stateA)
	_ = s.Read().QueryRow("SELECT state FROM titles WHERE id = ?", b).Scan(&stateB)
	if stateA != "removed" || stateB == "removed" {
		t.Fatalf("states %q and %q; want the protected one kept", stateA, stateB)
	}
	if _, err := os.Stat(filepath.Join(lf.Path, vA.FolderName, "movie.mkv")); !os.IsNotExist(err) {
		t.Errorf("the deleted title's file is still in its folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(lf.Path, vB.FolderName, "movie.mkv")); err != nil {
		t.Errorf("the protected copy moved: %v", err)
	}
}

// TestRemoveManyHandsOff: with hands-off mode on, a bulk delete with files
// touches none and says so.
func TestRemoveManyHandsOff(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	a, vA := bulkMovie(t, svc, lf, dune, 10)
	if err := parts.SetHandsOff(ctx, s, nil, true, domain.System); err != nil {
		t.Fatal(err)
	}
	p, err := svc.RemoveMany(ctx, []int64{a}, RemoveChoice{DeleteFiles: true}, true, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HandsOff || p.Files != 0 || p.Kept["kept"] != 1 || p.Applied != 1 {
		t.Fatalf("hands-off %v files %d kept %v applied %d", p.HandsOff, p.Files, p.Kept, p.Applied)
	}
	if _, err := os.Stat(filepath.Join(lf.Path, vA.FolderName, "movie.mkv")); err != nil {
		t.Fatalf("hands-off mode moved a file: %v", err)
	}
}

// missingRows adds n missing Files under v's folder, named extraN.mkv.
func missingRows(t *testing.T, s *database.Store, v mediafiles.Version, n int) {
	t.Helper()
	ctx := context.Background()
	fs, err := database.Select[mediafiles.File](ctx, s.Read(), "files", "version_id = ?", v.ID)
	if err != nil || len(fs) == 0 {
		t.Fatalf("no file to copy: %v", err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		for i := 0; i < n; i++ {
			f := fs[0]
			f.ID, f.State, f.RelativePath, f.SlotIDs = 0, "missing", fmt.Sprintf("%s/extra%03d.mkv", v.FolderName, i), nil
			if _, err := database.Insert(tx, "files", &f, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestRelinkSuggest: only a folder holding every missing file is picked.
// A copy with 251 missing files is judged on all of them, not the first
// 200; two copies sure of one folder are both left for the person.
func TestRelinkSuggest(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	a, vA := bulkMovie(t, svc, lf, dune, 10)
	missingRows(t, s, vA, 250)
	renamed := filepath.Join(lf.Path, "Dune Part Two")
	if err := os.Rename(filepath.Join(lf.Path, vA.FolderName), renamed); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RescanTitle(ctx, a, domain.System); err != nil {
		t.Fatal(err)
	}
	put := func(from, to int) {
		for i := from; i < to; i++ {
			if err := os.WriteFile(filepath.Join(renamed, fmt.Sprintf("extra%03d.mkv", i)), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(0, 220) // the first 200 are all there; the last 30 are not
	got, fine, err := svc.RelinkSuggest(ctx, []int64{a})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Missing != 251 || got[0].Pick != "" || got[0].Why != "some" || fine != 0 {
		t.Fatalf("part there = %+v; want 251 missing, nothing picked, why some", got)
	}
	put(220, 250)
	got, _, err = svc.RelinkSuggest(ctx, []int64{a})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Pick != "Dune Part Two" {
		t.Fatalf("all there = %+v; want Dune Part Two picked", got)
	}
	res := svc.RelinkMany(ctx, []RelinkChoice{{TitleID: a, VersionID: vA.ID, Folder: got[0].Pick}, {TitleID: a, VersionID: vA.ID, Folder: "Nothing There"}}, domain.System)
	if res[0].Error != "" || res[0].Found == 0 || res[1].Error == "" {
		t.Fatalf("relink results %+v; want the first back and the second refused", res)
	}
	if n := countRows(t, s, "files WHERE state = 'missing'"); n != 0 {
		t.Fatalf("%d files still missing after relinking", n)
	}
	got, fine, err = svc.RelinkSuggest(ctx, []int64{a})
	if err != nil || len(got) != 0 || fine != 1 {
		t.Fatalf("after relink: %+v, fine %d, %v; want nothing to do", got, fine, err)
	}
}

// TestRelinkSuggestShared: two copies whose files both sit in one folder
// are not picked for either.
func TestRelinkSuggestShared(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	lf := addFolder(t, s)
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	a, vA := bulkMovie(t, svc, lf, dune, 10)
	b, vB := bulkMovie(t, svc, lf, future, 10)
	still := dune // on disk all along, so the drive is plainly there
	still.Name, still.Year, still.IDs = "Heat", 1995, map[string]string{"tmdb": "949"}
	bulkMovie(t, svc, lf, still, 10)
	mixed := filepath.Join(lf.Path, "Mixed")
	if err := os.MkdirAll(mixed, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, v := range []mediafiles.Version{vA, vB} {
		if err := os.RemoveAll(filepath.Join(lf.Path, v.FolderName)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mixed, "movie.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a, b} {
		if _, err := svc.RescanTitle(ctx, id, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := svc.RelinkSuggest(ctx, []int64{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Pick != "" || got[1].Pick != "" || got[0].Why != "shared" || got[1].Why != "shared" {
		t.Fatalf("got %+v; want both unpicked as shared", got)
	}
	one, _, _ := svc.RelinkSuggest(ctx, []int64{a})
	if len(one) != 1 || one[0].Pick != "Mixed" {
		t.Fatalf("alone: %+v; want Mixed picked", one)
	}
}
