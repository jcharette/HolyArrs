package importer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ErrFolderNotThere says a Library folder looks unmounted: it is missing, or
// empty while the Library knows files in it. Nothing is written into it then,
// so a download never lands on the disk under a share that is not mounted.
var ErrFolderNotThere = errors.New("the Library folder is not there")

// FolderThere checks that a Library folder is really there before HolyArrs
// writes into it or rewrites what it knows about it. A folder that is missing
// fails. So does one with nothing in it but HolyArrs's own holding folder
// while the Library knows files in it (present ones or held ones): that is
// how a share looks when the folder is its mount point and it is not mounted.
// So does a folder that lost its marker (see otherDrive), which also tells a
// new Library folder without files from the empty one under its drive. made are
// files put there just now, which prove nothing.
func FolderThere(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder, made ...string) error {
	st, err := os.Stat(lf.Path)
	if err != nil || !st.IsDir() {
		return &NotThereError{Reason: "the folder is not there", Path: lf.Path}
	}
	if other, err := otherDrive(ctx, db, lf, made...); err != nil {
		return err
	} else if other {
		return &NotThereError{Reason: OtherDriveReason, Path: lf.Path, OtherDrive: true}
	}
	if !onlyOwnEntries(lf.Path) {
		return nil
	}
	if chosen, err := ChosenDrive(ctx, db, lf); err != nil || chosen {
		return err
	}
	n, err := mediafiles.KnownFilesIn(ctx, db, lf.ID, HoldingDir+"/")
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	// A held file the Library knows, seen on disk, shows the share is mounted:
	// deleting the last title leaves only those. Any other file in the holding
	// folder proves nothing, it may be on the local disk under the share (#1850).
	held, err := mediafiles.HeldPathsIn(ctx, db, lf.ID, HoldingDir+"/")
	if err != nil {
		return err
	}
	for _, rel := range held {
		if _, err := os.Lstat(filepath.Join(lf.Path, filepath.FromSlash(rel))); err == nil {
			return nil
		}
	}
	return &NotThereError{Reason: "the folder is empty", Path: lf.Path, Known: n, OtherDrive: true}
}

// NotThereError is ErrFolderNotThere with why, in the words the rescan
// already uses for an unreachable Library folder.
type NotThereError struct {
	Reason, Path string
	Known        int // files the Library knows in it
	// OtherDrive: a folder is there, but not the one HolyArrs used before. A
	// person can say it is right.
	OtherDrive bool
}

func (e *NotThereError) Error() string {
	return fmt.Sprintf("%s: %s (%s); is a drive or network share not mounted?", ErrFolderNotThere, e.Path, e.Reason)
}

func (e *NotThereError) Unwrap() error { return ErrFolderNotThere }

// OnlyOwnEntries says a Library folder is missing, empty, or holds only what
// HolyArrs itself makes there.
func OnlyOwnEntries(dir string) bool { return onlyOwnEntries(dir) }

// onlyOwnEntries reports whether dir holds nothing but what HolyArrs itself
// makes there (the holding folder, check probes). It reads a few entries at a
// time and stops at the first other one, so a big Library folder costs little.
func onlyOwnEntries(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return true
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(16)
		for _, name := range names {
			if name != HoldingDir && name != GoneDir && name != ProcessingDir && !strings.HasPrefix(name, ".holyarrs-check-") && !strings.HasPrefix(name, ".holyarrs-link-") && !IsMarker(name) {
				return false
			}
		}
		if err != nil {
			return true // the end, or a read error: nothing else was seen
		}
	}
}

// folderThere stops an import before it places anything when its Library
// folder is not there. Its Slots stay importing, so the stranded-imports loop
// tries again every 10 minutes and the import goes on once the share is back.
// The first time, a warning tells the person why it waits.
func (im *Importer) folderThere(ctx context.Context, lf mediafiles.LibraryFolder, first bool, downloadID int64, by domain.Actor) error {
	err := FolderThere(ctx, im.Store.Read(), lf)
	var nt *NotThereError
	if !errors.As(err, &nt) {
		return err
	}
	log.Printf("importer: download %d waits: %v", downloadID, err)
	if first {
		e := &domain.Event{Actor: by, Kind: domain.EventFolderUnreachable, Summary: "Library folder " + lf.Label + " cannot be reached (" + nt.Reason + "); the import waits until it is back",
			Data: map[string]any{"library_folder_id": lf.ID, "path": lf.Path, "reason": nt.Reason, "download_id": downloadID}, GroupKey: "download:" + strconv.FormatInt(downloadID, 10)}
		if im.Store.AddEvent(ctx, e) == nil {
			im.publish("event", e)
		}
	}
	return err
}

// placeFiles puts the files of an import in place and looks after each one
// whether the drive is still there. When it went away, that file is on the disk
// under it: nothing is written down then, and the import does it again once the
// drive is back. A file that was moved goes back at once, while it can still be
// reached.
func (im *Importer) placeFiles(ctx context.Context, lf mediafiles.LibraryFolder, imp *mediafiles.Import, plan []mediafiles.PlanStep, resumable map[string]time.Time) error {
	proof := imp.Result
	res, err := execute(plan, trackCopy(*imp.DownloadID, im.Ops), resumable, func(target string) error { return im.landed(ctx, lf, imp, target) })
	imp.Result = res
	keepProof(imp.Result, proof)
	if err != nil {
		log.Printf("importer: download %d waits: %v", *imp.DownloadID, err)
		restoreMoves(imp)
	}
	return err
}

// landed says a file that was just placed is in the Library folder, not on the
// disk under it. made is as in FolderThere.
func (im *Importer) landed(ctx context.Context, lf mediafiles.LibraryFolder, imp *mediafiles.Import, target string, made ...string) error {
	seen, err := driveSeen(ctx, im.Store.Read(), lf, imp)
	if err == nil && !seen {
		err = FolderThere(ctx, im.Store.Read(), lf, made...)
	}
	if err != nil {
		return err
	}
	if _, err := os.Lstat(target); err != nil { // the drive is back already
		return &NotThereError{Reason: "the folder is not there", Path: lf.Path}
	}
	return nil
}

// stillThere looks a last time before the import is written down: the drive can
// go away after the last file too, while subtitles and other files follow.
func (im *Importer) stillThere(ctx context.Context, lf mediafiles.LibraryFolder, imp *mediafiles.Import, by domain.Actor) error {
	seen, err := driveSeen(ctx, im.Store.Read(), lf, imp)
	if err == nil && !seen {
		err = im.folderThere(ctx, lf, false, *imp.DownloadID, by)
	}
	if err == nil && crashAt != nil {
		err = crashAt("placed")
	}
	return err
}

// driveSeen says the drive an import started on is still there: its marker is,
// or an old copy the import set aside. With that copy aside, the folder can
// look empty.
func driveSeen(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder, imp *mediafiles.Import) (bool, error) {
	name, err := mediafiles.FolderMarker(ctx, db, lf.ID)
	if err != nil || name != "" && markerSeen(lf.Path, name) {
		return err == nil, err
	}
	for _, r := range imp.Result {
		if r.HeldAside != "" {
			if _, err := os.Lstat(r.HeldAside); err == nil {
				return true, nil
			}
		}
	}
	return false, nil
}

// placeByHand is place for a file a person imports. When the drive went away
// meanwhile, the file it made goes again and the original stays. held is where
// the old copy was set aside, if there was one.
func (im *Importer) placeByHand(ctx context.Context, lf mediafiles.LibraryFolder, held string, st mediafiles.PlanStep, ops Ops) mediafiles.PlaceResult {
	_, before := os.Lstat(st.TargetPath)
	var made []string
	if errors.Is(before, os.ErrNotExist) {
		made = []string{filepath.Clean(st.TargetPath)}
	}
	res := place(st, ops, time.Time{})
	if res.Outcome != "placed" {
		return res
	}
	aside := &mediafiles.Import{Result: []mediafiles.PlaceResult{{HeldAside: held}}}
	if err := im.landed(ctx, lf, aside, st.TargetPath, made...); err != nil {
		for _, p := range made {
			_ = os.Remove(p)
		}
		return mediafiles.PlaceResult{SourceFile: st.SourceFile, PlacedBy: "none", Outcome: "refused", Error: err.Error()}
	}
	return res
}
