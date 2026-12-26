package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// SweepStaleParts removes the half copies a cut-off copy left in dir. One that
// is being written now stays.
func SweepStaleParts(dir string) { sweepStaleParts(dir) }

func sweepStaleParts(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if _, live := activeParts.Load(p); live || !isPart(e) {
			continue
		}
		_ = os.Remove(p)
	}
}

// isPart says whether a folder entry is a copy of ours that has no name yet.
func isPart(e os.DirEntry) bool {
	return e.Type().IsRegular() && strings.HasPrefix(e.Name(), ".holyarrs-") && strings.HasSuffix(e.Name(), ".part")
}

// placesOf lists the folders these imports copy files into, each one once:
// where a file goes, and where the copy it replaces is held.
func placesOf(imps []mediafiles.Import) []string {
	var dirs []string
	for _, imp := range imps {
		for _, st := range imp.Plan {
			if st.Method == "hardlink" && st.TargetPath != "" {
				dirs = append(dirs, filepath.Dir(st.TargetPath))
			}
		}
		for _, r := range imp.Result {
			for _, held := range append([]string{r.HeldAside}, r.HeldAsideMore...) {
				if held != "" {
					dirs = append(dirs, filepath.Dir(held))
				}
			}
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// sweepPlaces removes the half copies in dirs, so they are gone before the
// free space is counted. A plan that is only looked at needs that too: it
// counts the same space. The caller holds the files lock.
func sweepPlaces(ctx context.Context, db *sql.DB, dirs []string) {
	there, _ := placesThere(ctx, db, dirs)
	for _, dir := range there {
		sweepStaleParts(dir)
	}
}

// placesThere picks the folders of dirs that lie in a Library folder HolyArrs
// may change. away are the ones whose Library folder is not there now.
func placesThere(ctx context.Context, db *sql.DB, dirs []string) (there, away []string) {
	if len(dirs) == 0 {
		return nil, nil
	}
	folders, err := database.Select[mediafiles.LibraryFolder](ctx, db, "library_folders", "look_only = 0")
	if err != nil {
		return nil, dirs
	}
	asked := map[int64]error{}
	for _, dir := range dirs {
		i := slices.IndexFunc(folders, func(lf mediafiles.LibraryFolder) bool {
			return filepath.Clean(lf.Path) == dir || under(lf.Path, dir)
		})
		if i < 0 {
			continue
		}
		lf := folders[i]
		if _, ok := asked[lf.ID]; !ok {
			asked[lf.ID] = FolderThere(ctx, db, lf)
		}
		switch {
		case asked[lf.ID] != nil:
			away = append(away, dir)
		case insideReal(lf.Path, dir):
			there = append(there, dir)
		}
	}
	return there, away
}

// SweepCutOff removes the half copies of the imports that were cut off before
// this start, also when no retry comes: the download was removed, or the retry
// goes to another folder. It works once per start; a folder that is not there
// is looked at again on the next call. Only one goroutine may call it.
func (im *Importer) SweepCutOff(ctx context.Context) error {
	db := im.Store.Read()
	if im.cutOff == nil {
		imps, err := database.Select[mediafiles.Import](ctx, db, "imports", "state = 'placing'")
		if err != nil {
			return err
		}
		dirs := placesOf(imps)
		im.cutOff = &dirs
	}
	// Asked before the lock: a share that hangs must not hold up all file work.
	there, away := placesThere(ctx, db, *im.cutOff)
	if len(there) == 0 {
		im.cutOff = &away
		return nil
	}
	// A long copy holds the lock: the next call tries again.
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	unlock, err := im.Store.LockFilesCtx(wait)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	} else if err != nil {
		return err
	}
	defer unlock()
	for _, dir := range there {
		sweepStaleParts(dir)
	}
	im.cutOff = &away
	return nil
}
