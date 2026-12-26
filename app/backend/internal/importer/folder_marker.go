package importer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/files"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A Library folder gets a small hidden file once it is known to be the right
// one. An empty folder without that file is then the one under a drive that is
// not mounted, also when the Library knows no file there yet. Each file has a
// name of its own, so one left on the disk under the drive never counts.
const (
	markerPrefix = ".holyarrs-folder-"
	// markerOnShare is in the name of a marker put on a network share.
	markerOnShare = "-net"
	// markerChosen ends the name of a marker a person asked for on a new drive:
	// known files that are not there then prove nothing.
	markerChosen = "-new"
	markerText   = "HolyArrs made this file to tell this folder from an empty one while a drive or share is not mounted. Please leave it here.\n"
)

// OtherDriveReason is why a folder that lost its marker is not used.
const OtherDriveReason = "the folder is empty or holds other files, so it does not look like the drive HolyArrs used before"

// shareKind names the filesystem of a folder; tests replace it.
var shareKind = files.IsNetworkShare

// onNetworkShare says dir is certainly on a network share now. FUSE and Docker
// Desktop folders do not count: the disk under one can look the same.
func onNetworkShare(dir string) bool {
	_, kind, err := shareKind(dir)
	if err != nil {
		return false
	}
	switch kind {
	case "nfs", "smb", "cifs", "smb2", "afs", "gpfs", "lustre", "coda":
		return true
	}
	return false
}

// IsMarker says name is a marker file of a Library folder. It is no content: a
// folder with nothing else in it is empty.
func IsMarker(name string) bool { return strings.HasPrefix(name, markerPrefix) }

// markerSeen says the marker file name is in dir.
func markerSeen(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

// otherDrive says a Library folder had a marker and is now another folder: the
// marker is gone and nothing else shows that the drive is there. A folder that
// never got a marker is not judged.
func otherDrive(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder, made ...string) (bool, error) {
	name, err := mediafiles.FolderMarker(ctx, db, lf.ID)
	if err != nil || name == "" || lf.LookOnly || markerSeen(lf.Path, name) {
		return false, err // nothing is ever put in a look-only folder
	}
	// Marked on a local disk and on a share now: the share came back.
	if !strings.Contains(name, markerOnShare) && onNetworkShare(lf.Path) {
		return false, nil
	}
	known, err := knownFilesSeen(ctx, db, lf, made...)
	return !known, err
}

// knownFilesSeen says the files the Library knows in lf are on disk: at least
// half of the first ones. One alone proves nothing, it may have landed on the
// disk under the drive. Nor does another file at a place where an import is
// putting one now, or put it just now (made): that one may have landed there.
// Without present files, a held one is enough.
func knownFilesSeen(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder, made ...string) (bool, error) {
	known, err := mediafiles.PresentFilesIn(ctx, db, lf.ID, 50)
	if err != nil {
		return false, err
	}
	placing, err := mediafiles.PlacingTargets(ctx, db)
	if err != nil {
		return false, err
	}
	seen := 0
	for _, f := range known {
		p := filepath.Join(lf.Path, filepath.FromSlash(f.Path))
		if _, err := os.Lstat(p); err != nil || slices.Contains(made, p) {
			continue
		}
		if slices.Contains(placing, p) {
			if fi, err := os.Stat(p); err != nil || fi.Size() != f.Size {
				continue
			}
		}
		seen++
	}
	if len(known) > 0 {
		return seen >= (len(known)+1)/2, nil
	}
	held, err := mediafiles.HeldPathsIn(ctx, db, lf.ID, HoldingDir+"/")
	if err != nil {
		return false, err
	}
	for _, rel := range held {
		if _, err := os.Lstat(filepath.Join(lf.Path, filepath.FromSlash(rel))); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// ChosenDrive says a person took the drive that is at lf now as the right one.
func ChosenDrive(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder) (bool, error) {
	name, err := mediafiles.FolderMarker(ctx, db, lf.ID)
	return err == nil && strings.HasSuffix(name, markerChosen) && markerSeen(lf.Path, name), err
}

// ChooseDrive is MarkFolder for a drive a person says is right, also when it is
// empty while the Library knows files in the folder.
func ChooseDrive(ctx context.Context, st *database.Store, lf mediafiles.LibraryFolder) error {
	return markAs(ctx, st, lf, markerChosen)
}

// MarkFirst is MarkFolder for a folder that never had a marker.
func MarkFirst(ctx context.Context, st *database.Store, lf mediafiles.LibraryFolder) error {
	if name, err := mediafiles.FolderMarker(ctx, st.Read(), lf.ID); err != nil || name != "" {
		return err
	}
	return MarkFolder(ctx, st, lf)
}

// MarkFolder puts a new marker file in a Library folder and stores its name.
// Call it only when the folder is known to be the right one: a person said so,
// or its files are there. When the file cannot be written the folder has no
// marker and is judged by its files alone.
func MarkFolder(ctx context.Context, st *database.Store, lf mediafiles.LibraryFolder) error {
	return markAs(ctx, st, lf, "")
}

func markAs(ctx context.Context, st *database.Store, lf mediafiles.LibraryFolder, end string) error {
	if onNetworkShare(lf.Path) {
		end = markerOnShare + end
	}
	old, err := mediafiles.FolderMarker(ctx, st.Read(), lf.ID)
	if err != nil {
		return err
	}
	name := writeMarker(lf.Path, end)
	if err := mediafiles.SetFolderMarker(ctx, st, lf.ID, name); err != nil {
		DropMarker(lf.Path, name)
		return err
	}
	DropMarker(lf.Path, old)
	return nil
}

// KeepMarked puts a marker in a Library folder that has none, once its files or
// a network share show it is the right folder.
func KeepMarked(ctx context.Context, st *database.Store, lf mediafiles.LibraryFolder) error {
	name, err := mediafiles.FolderMarker(ctx, st.Read(), lf.ID)
	if err != nil || name != "" && markerSeen(lf.Path, name) {
		return err
	}
	if gone, err := otherDrive(ctx, st.Read(), lf); err != nil || gone {
		return err
	}
	if !onNetworkShare(lf.Path) {
		if known, err := knownFilesSeen(ctx, st.Read(), lf); err != nil || !known {
			return err
		}
	}
	return MarkFolder(ctx, st, lf)
}

// DropMarker removes a marker file HolyArrs put in dir.
func DropMarker(dir, name string) {
	if IsMarker(name) && filepath.Base(name) == name {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// writeMarker makes a marker file in dir and returns its name, "" when it
// cannot be made or is not seen afterwards. end is the end of the name.
func writeMarker(dir, end string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	name := markerPrefix + hex.EncodeToString(b) + end
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return ""
	}
	_, err = f.WriteString(markerText)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil || !markerSeen(dir, name) {
		_ = os.Remove(p)
		return ""
	}
	_ = files.SyncDir(dir) // some shares cannot
	return name
}
