package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// missingWaitDays is how long a File a rescan marked missing holds an InSight
// delete back: a drive that dropped out of a pool looks just like files
// deleted by hand, and this is time to notice it.
const missingWaitDays = 30

// outOfSight says why an InSight delete has to wait for a File: what the disk
// shows is not what the Library says, so the next rescan has to settle it, or
// a rescan marked the File missing not long ago, or its Library folder is away.
func outOfSight(ctx context.Context, db Reader, lf mediafiles.LibraryFolder, f mediafiles.File, now time.Time) error {
	full := filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath))
	_, err := os.Stat(full) // through a link, as the rescan looks
	switch {
	case f.LeftoverReason != nil && *f.LeftoverReason == "extra":
		return nil // a trailer or featurette is never the movie itself
	case f.State != "missing" && err != nil:
		return fmt.Errorf("a file of it cannot be seen: %w", err)
	case f.State == "missing" && err == nil:
		return fmt.Errorf("%s is back on disk, the next rescan takes it in", full)
	case f.State == "missing" && f.CheckedAt != nil && f.CheckedAt.After(now.AddDate(0, 0, -missingWaitDays)):
		return fmt.Errorf("%s has been missing since %s, less than %d days", full, f.CheckedAt.Format(time.DateOnly), missingWaitDays)
	case f.State == "missing":
		return importer.FolderThere(ctx, db, lf)
	}
	return nil
}
