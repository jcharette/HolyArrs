package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func diskText(lf mediafiles.LibraryFolder, rel string) string {
	b, _ := os.ReadFile(filepath.Join(lf.Path, filepath.FromSlash(rel)))
	return string(b)
}

// #2899: an import was cut off right after it moved the old copy aside, and
// nothing finished it, so no row says where the copy waits. The clean-up puts
// it back, or keeps it when that cannot be. A copy the Library does not miss
// goes as before.
func TestCleanHoldingAndACopyNobodyNames(t *testing.T) {
	const back, kept, gone = "back", "kept", "gone"
	do := func(q string) func(*testing.T, *database.Store, mediafiles.LibraryFolder, mediafiles.File) {
		return func(t *testing.T, s *database.Store, _ mediafiles.LibraryFolder, f mediafiles.File) {
			setFile(t, s, f.ID, q)
		}
	}
	put := func(rel, text string) func(*testing.T, *database.Store, mediafiles.LibraryFolder, mediafiles.File) {
		return func(t *testing.T, _ *database.Store, lf mediafiles.LibraryFolder, _ mediafiles.File) {
			writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(rel)), text)
		}
	}
	const folder = "Dune - Part Two (2024)"
	const rel = folder + "/Dune - Part Two (2024) 1080p BluRay.mkv"
	for _, c := range []struct {
		name, suffix, want string
		change             func(*testing.T, *database.Store, mediafiles.LibraryFolder, mediafiles.File)
	}{
		{"nobody finished the import", "", back, nil},
		{"a rescan called it missing", "", back, do("UPDATE files SET state = 'missing' WHERE id = ?")},
		{"held as name.1", ".1", back, nil},
		{"its size changed since", "", back, do("UPDATE files SET size = 0 WHERE id = ?")},
		{"a file of another size at its place", "", kept, put(rel, "in the way")},
		{"its folder is gone", "", kept, func(t *testing.T, _ *database.Store, lf mediafiles.LibraryFolder, _ mediafiles.File) {
			if err := os.RemoveAll(filepath.Join(lf.Path, folder)); err != nil {
				t.Fatal(err)
			}
		}},
		{"the Library has its file", "", gone, put(rel, "VIDEO:"+rel)},
		{"a row names it, an ordinary replaced copy", "", gone, func(t *testing.T, s *database.Store, _ mediafiles.LibraryFolder, f mediafiles.File) {
			setFile(t, s, f.ID+2, "UPDATE files SET state = 'replaced', relative_path = ? WHERE id = ?", importer.HoldingDir+"/"+now.AddDate(0, 0, -10).Format("2006-01-02")+"/"+rel)
		}},
		{"the title was removed", "", gone, do("UPDATE titles SET state = 'removed' WHERE id = (SELECT v.title_id FROM versions v JOIN files f ON f.version_id = v.id WHERE f.id = ?)")},
		{"another copy fills its Slot", "", gone, do("UPDATE slots SET file_id = (SELECT max(id) FROM files) WHERE id IN (SELECT j.value FROM files f, json_each(f.slot_ids) j WHERE f.id = ?)")},
		{"the Library expects nothing there", "", gone, do("UPDATE files SET relative_path = 'elsewhere/x.mkv' WHERE id = ?")},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, lf, _, fs := deleteWorld(t)
			ctx := context.Background()
			setFile(t, s, fs[0].ID, "UPDATE files SET size = ? WHERE id = ?", len("video:"+rel))
			setFile(t, s, fs[0].ID, "UPDATE slots SET file_id = (SELECT id FROM files WHERE id = ?)")
			day := importer.HoldingDir + "/" + svc.now().AddDate(0, 0, -10).Format("2006-01-02") + "/"
			held := day + rel + c.suffix
			writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(held)), "video:"+rel)
			if err := os.Remove(filepath.Join(lf.Path, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
			// Another file deleted that day goes in every case, and does not come back.
			other := day + fs[1].RelativePath
			writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(other)), "x")
			setFile(t, s, fs[1].ID, "UPDATE files SET state = 'gone', updated_at = '2020-01-01T00:00:00.000000000Z', relative_path = ? WHERE id = ?", other)
			if err := os.Remove(filepath.Join(lf.Path, filepath.FromSlash(fs[1].RelativePath))); err != nil {
				t.Fatal(err)
			}
			if c.change != nil {
				c.change(t, s, lf, fs[0])
			}
			if _, err := svc.CleanHolding(ctx, domain.System); err != nil {
				t.Fatal(err)
			}
			if (diskText(lf, rel) == "video:"+rel) != (c.want == back) || onDisk(lf, held) != (c.want == kept) {
				t.Fatalf("want %s: at its place %q, held %v", c.want, diskText(lf, rel), onDisk(lf, held))
			}
			if onDisk(lf, other) || onDisk(lf, fs[1].RelativePath) {
				t.Fatal("the other file of that day is still there")
			}
			if f := fileRow(t, s, fs[0].ID); c.want == back && (f.State != "present" || f.RelativePath != rel) {
				t.Fatalf("row %s %s", f.State, f.RelativePath)
			}
		})
	}
}
