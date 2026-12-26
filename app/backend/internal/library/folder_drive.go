package library

import (
	"context"
	"errors"
	"log"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// otherDriveNote is the health reason of a Library folder whose drive is not
// the one HolyArrs used before.
const otherDriveNote = "this folder is empty or does not look like the drive used before, so nothing is put there; is a drive or share not mounted?"

// lostDrive says the folder no longer has its marker: another drive, or none, is
// at its path now.
func lostDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder) bool {
	var nt *importer.NotThereError
	return errors.As(importer.FolderThere(ctx, s.Read(), lf), &nt) && nt.OtherDrive
}

// keptDrive says the folder is still on its drive, and makes its marker when that
// is gone or was never there.
func keptDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder) bool {
	if lostDrive(ctx, s, lf) {
		return false
	}
	markDrive(ctx, s, lf, importer.KeepMarked)
	return true
}

// MarkFolders gives the Library folders from before there were markers theirs, as
// soon as the app starts. It checks nothing else.
func (s *Service) MarkFolders(ctx context.Context) error {
	lfs, err := database.Select[mediafiles.LibraryFolder](ctx, s.Store.Read(), "library_folders", "look_only = 0 AND stand_in = 0")
	for _, lf := range lfs {
		keptDrive(ctx, s.Store, lf)
	}
	return err
}

// checkDrive adds to a folder check whether the right drive is there. A folder
// that shows it is gets its marker when it has none.
func checkDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder, h Health) Health {
	if h.State != "missing" && lostDrive(ctx, s, lf) { // the folder under a drive is often read-only
		h.State, h.Reason = "missing", otherDriveNote
	}
	if !h.Usable() {
		return h
	}
	mark := importer.KeepMarked
	if lf.HealthCheckedAt == nil || lf.Health == "read_only" {
		mark = importer.MarkFirst // the first check that can write to it
	}
	markDrive(ctx, s, lf, mark)
	return h
}

// markDrive runs mark on lf. A marker that cannot be stored is only logged: the
// folder is then judged by its files alone.
func markDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder, mark func(context.Context, *database.Store, mediafiles.LibraryFolder) error) {
	if err := mark(context.WithoutCancel(ctx), s, lf); err != nil {
		log.Printf("library: marking the Library folder %s: %v", lf.Path, err)
	}
}

// useThisDrive takes the drive at the folder's path as the right one, because
// a person said so. A check then stores the folder as fine again.
func useThisDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder) error {
	if lf.LookOnly {
		return nil
	}
	if h := CheckFolder(lf.Path, nil); !h.Usable() {
		return &FolderError{Health: h}
	}
	return importer.ChooseDrive(ctx, s, lf)
}

// NoteDrive looks whether lf's drive is there and stores the answer when it
// changed, so Settings says the same as the health check. A drive that is back
// gets the full check the next time. It is true when another drive, or none, is
// at the folder's path.
func NoteDrive(ctx context.Context, s *database.Store, lf mediafiles.LibraryFolder) (bool, error) {
	lost := lostDrive(ctx, s, lf)
	if lost == (lf.HealthReason == otherDriveNote) {
		return lost, nil
	}
	health, reason := "ok", ""
	if lost {
		health, reason = "missing", otherDriveNote
	}
	return lost, mediafiles.SetFolderHealth(ctx, s, lf, health, reason)
}
