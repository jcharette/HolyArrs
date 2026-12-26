package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// diskListMax caps each list of a disk check; a second check gives the rest.
const diskListMax = 500

// DiskEntry is one File record that does not match the disk.
type DiskEntry struct {
	FileID int64  `json:"file_id"`
	Title  string `json:"title"`
	Path   string `json:"path"`
}

// DiskTitle is a title with File records and none of those files on disk.
type DiskTitle struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// DiskReport compares one Library folder's records with its disk. The totals
// count everything found; the lists stop at diskListMax.
type DiskReport struct {
	FolderID int64 `json:"folder_id"`
	// Reason is why the folder cannot be read; nothing is compared then.
	Reason string `json:"reason,omitempty"`
	// Empty: the folder holds nothing (or only HolyArrs's own folders)
	// although files are known in it, as after a dropped mount.
	Empty bool `json:"empty"`
	// MostlyGone: most known files are gone at once, as when a share drops
	// but leaves something behind. A rescan marks none missing then.
	MostlyGone bool        `json:"mostly_gone"`
	Checked    int         `json:"checked"`
	Unread     int         `json:"unread"`
	Gone       []DiskEntry `json:"gone"`
	Back       []DiskEntry `json:"back"`
	Titles     []DiskTitle `json:"titles"`
	GoneN      int         `json:"gone_total"`
	BackN      int         `json:"back_total"`
	TitlesN    int         `json:"titles_total"`
	// Still lists files marked missing earlier and still gone that can be
	// looked for again: kept up to date, not protected and not busy.
	Still  []DiskEntry `json:"still_missing"`
	StillN int         `json:"still_missing_total"`
	// StillLeft counts the other files marked missing and still gone: Keep up
	// to date is off, or the copy is protected or busy.
	StillLeft int `json:"still_left"`
	// StillMostlyGone: most files are off disk, those marked missing earlier
	// counted too, so looking for them again needs the drive checked first.
	StillMostlyGone bool `json:"still_mostly_gone"`
	// NoFiles counts titles that use this folder and have no File record.
	NoFiles int `json:"no_files"`
}

// DiskFix names what to bring in line with the disk.
type DiskFix struct {
	Missing []int64 `json:"missing"`
	Present []int64 `json:"present"`
	// LookAgain are files marked missing whose movie, episode or track is
	// wanted again, whatever the deleted-file choice in the settings is.
	LookAgain []int64 `json:"look_again"`
	// Remove are titles to take out of the Library, files left on disk.
	Remove []int64 `json:"remove"`
	// Mounted says the owner checked the drive or share is mounted; needed to
	// mark files missing, look for them again or remove titles in an empty or
	// mostly gone folder.
	Mounted bool `json:"mounted"`
}

// DiskFixed counts what a fix changed. Skipped records and titles no longer
// fit (back on disk, moved, changed); NotRemoved names titles kept whole.
type DiskFixed struct {
	Missing    int      `json:"missing"`
	Present    int      `json:"present"`
	LookAgain  int      `json:"look_again"`
	Removed    int      `json:"removed"`
	Skipped    int      `json:"skipped"`
	NotRemoved []string `json:"not_removed"`
}

// ErrNotMounted refuses to mark files missing or remove titles in an empty or
// mostly gone folder until the owner says the drive is mounted.
var ErrNotMounted = errors.New("most files in this folder are gone at once; check that the drive or share is mounted, then confirm")

type diskState int

const (
	diskThere diskState = iota
	diskGone
	diskUnknown
)

// lookOnDisk says whether a recorded file is there. A file renamed only in
// letter case counts as there: a rescan points the record at it.
func lookOnDisk(root, rel string, dirs map[string][]os.DirEntry) diskState {
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return diskUnknown
	}
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	switch {
	case err == nil:
		return diskThere
	case !errors.Is(err, fs.ErrNotExist):
		return diskUnknown
	case caseMatch(root, rel, dirs) != "":
		return diskThere
	}
	return diskGone
}

// mostlyGone is the rescan's dropped-mount rule: all of two or more known
// files gone, or more than half of at least massGoneMin.
func mostlyGone(gone, known int) bool {
	return gone >= 2 && gone == known || gone >= massGoneMin && gone*2 > known
}

// CheckDisk compares a Library folder's File records with the disk. It only
// reads: nothing on disk or in the database changes.
func (s *Service) CheckDisk(ctx context.Context, folderID int64) (DiskReport, error) {
	db := s.Store.Read()
	r := DiskReport{FolderID: folderID, Gone: []DiskEntry{}, Back: []DiskEntry{}, Titles: []DiskTitle{}, Still: []DiskEntry{}}
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", folderID, &lf); err != nil {
		return r, err
	}
	files, err := mediafiles.DiskFolderFiles(ctx, db, folderID)
	if err != nil {
		return r, err
	}
	if r.NoFiles, err = mediafiles.TitlesWithoutFiles(ctx, db, folderID); err != nil {
		return r, err
	}
	switch unreachable(lf.Path, len(files)) {
	case "":
		r.Empty = onlyOwnFolders(lf.Path, len(files))
	case "the folder is empty":
		r.Empty = true
	default:
		r.Reason = "the folder is not there or cannot be read"
		return r, nil
	}
	again, err := mediafiles.LookAgainFiles(ctx, db, folderID)
	if err != nil {
		return r, err
	}
	titles := map[int64]mediafiles.Title{} // by Version
	titleOf := func(versionID int64) (mediafiles.Title, error) {
		if t, ok := titles[versionID]; ok {
			return t, nil
		}
		var v mediafiles.Version
		var t mediafiles.Title
		if err := database.Get(ctx, db, "versions", versionID, &v); err != nil {
			return t, err
		}
		err := database.Get(ctx, db, "titles", v.TitleID, &t)
		titles[versionID] = t
		return t, err
	}
	dirs := map[string][]os.DirEntry{}
	var lost []int64 // titles with a file off disk here, in the order found
	seen := map[int64]bool{}
	present := 0 // files recorded present that could be looked at
	offDisk := 0 // files not there, whatever is recorded
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		r.Checked++
		at := lookOnDisk(lf.Path, f.RelativePath, dirs)
		if at == diskUnknown {
			r.Unread++
			continue
		}
		if f.State == "present" {
			present++
		}
		t, err := titleOf(f.VersionID)
		if err != nil {
			return r, err
		}
		if at == diskGone {
			offDisk++
		}
		if at == diskGone && !seen[t.ID] {
			seen[t.ID] = true
			lost = append(lost, t.ID)
		}
		e := DiskEntry{FileID: f.ID, Title: t.Name, Path: f.RelativePath}
		switch {
		case at == diskGone && f.State == "present":
			r.GoneN++
			if len(r.Gone) < diskListMax {
				r.Gone = append(r.Gone, e)
			}
		case at == diskThere && f.State == "missing":
			r.BackN++
			if len(r.Back) < diskListMax {
				r.Back = append(r.Back, e)
			}
		case at == diskGone && again[f.ID]:
			r.StillN++
			if len(r.Still) < diskListMax {
				r.Still = append(r.Still, e)
			}
		case at == diskGone && f.Role == "main" && len(f.SlotIDs) > 0:
			r.StillLeft++
		}
	}
	r.MostlyGone = !r.Empty && mostlyGone(r.GoneN, present)
	r.StillMostlyGone = !r.Empty && mostlyGone(offDisk, r.Checked-r.Unread)
	known := map[int64][]string{}
	for _, id := range lost {
		name, n, err := s.titleOffDisk(ctx, id, lf.ID, known, dirs)
		if err != nil {
			return r, err
		}
		if n == 0 {
			continue
		}
		r.TitlesN++
		if len(r.Titles) < diskListMax {
			r.Titles = append(r.Titles, DiskTitle{ID: id, Name: name, Files: n})
		}
	}
	return r, nil
}

// onlyOwnFolders says a folder the Library knows files in holds nothing but
// what HolyArrs itself makes there, as a share that is not mounted can.
func onlyOwnFolders(dir string, known int) bool { return known > 0 && importer.OnlyOwnEntries(dir) }

// folderSeen says a Library folder is certainly there: at least one of the
// first files the Library knows in it is on disk. An empty folder, or a file
// the Library doesn't know, proves nothing about a share. known keeps those
// paths, so many titles ask the database once and the disk each time.
func (s *Service) folderSeen(ctx context.Context, p mediafiles.FilePlace, known map[int64][]string, dirs map[string][]os.DirEntry) (bool, error) {
	paths, ok := known[p.FolderID]
	if !ok {
		var err error
		if paths, err = mediafiles.FolderFilePaths(ctx, s.Store.Read(), p.FolderID, 50); err != nil {
			return false, err
		}
		known[p.FolderID] = paths
	}
	for _, rel := range paths {
		switch lookOnDisk(p.Root, rel, dirs) {
		case diskThere:
			return true, nil
		case diskUnknown: // a share that fails: don't wait for it again
			known[p.FolderID] = nil
			return false, nil
		}
	}
	known[p.FolderID] = nil // a no holds for the other titles too, they stay
	return false, nil
}

// titleOffDisk gives a title's name and File record count when every one of
// its files, in every Library folder, is certainly not on disk; 0 otherwise.
// The owner confirms that the checked folder is mounted, and only that one: a
// title with a file in another folder stays until that one is seen to be there.
// It looks at shares that may hang, so never call it with a lock held.
func (s *Service) titleOffDisk(ctx context.Context, titleID, checkedID int64, known map[int64][]string, dirs map[string][]os.DirEntry) (string, int, error) {
	places, err := mediafiles.TitleFilePlaces(ctx, s.Store.Read(), titleID)
	if err != nil || len(places) == 0 {
		return "", 0, err
	}
	readable := map[string]bool{}
	for _, p := range places {
		ok, seen := readable[p.Root]
		if !seen {
			if p.FolderID == checkedID {
				ok = unreachable(p.Root, 0) == ""
			} else if ok, err = s.folderSeen(ctx, p, known, dirs); err != nil {
				return "", 0, err
			}
			readable[p.Root] = ok
		}
		if !ok || lookOnDisk(p.Root, p.Path, dirs) != diskGone {
			return "", 0, nil
		}
	}
	return places[0].Title, len(places), nil
}

// FixDisk brings the named records in line with the disk, after looking at
// each again: files are marked missing or present as a rescan would, and
// titles with no file left are removed from the Library. Files marked missing
// earlier can be looked for again. No file is touched.
func (s *Service) FixDisk(ctx context.Context, folderID int64, fix DiskFix, by domain.Actor) (DiskFixed, error) {
	res := DiskFixed{NotRemoved: []string{}}
	db := s.Store.Read()
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", folderID, &lf); err != nil {
		return res, err
	}
	files, err := mediafiles.DiskFolderFiles(ctx, db, folderID)
	if err != nil {
		return res, err
	}
	why := unreachable(lf.Path, len(files))
	if why != "" && why != "the folder is empty" {
		res.Skipped = len(fix.Missing) + len(fix.Present) + len(fix.LookAgain) + len(fix.Remove)
		return res, nil
	}
	// The dropped-mount guard is decided here, without the locks, so a share
	// that hangs is never looked at while imports and renames wait.
	dirs := map[string][]os.DirEntry{}
	gone, present, offDisk := 0, 0, 0
	byID := map[int64]mediafiles.File{}
	for _, f := range files {
		byID[f.ID] = f
		if f.State != "present" && len(fix.LookAgain)+len(fix.Remove) == 0 {
			continue
		}
		off := lookOnDisk(lf.Path, f.RelativePath, dirs) == diskGone
		if off {
			offDisk++
		}
		if f.State == "present" {
			present++
			if off {
				gone++
			}
		}
	}
	risky := why == "the folder is empty" || onlyOwnFolders(lf.Path, len(files)) || mostlyGone(gone, present)
	// Files marked missing while a drive was away count here too: looking for
	// them again would download all of them, and removing would empty the Library.
	riskyAgain := len(fix.LookAgain)+len(fix.Remove) > 0 && (risky || mostlyGone(offDisk, len(files)))
	if (risky && len(fix.Missing)+len(fix.Remove) > 0 || riskyAgain) && !fix.Mounted {
		return res, ErrNotMounted
	}
	err = s.withRescanLocks(ctx, func() error {
		for _, c := range []struct {
			ids      []int64
			from, to string
			want     diskState
			n        *int
		}{{fix.Missing, "present", "missing", diskGone, &res.Missing}, {fix.Present, "missing", "present", diskThere, &res.Present}} {
			for _, id := range c.ids {
				f, known := byID[id]
				if !known {
					res.Skipped++
					continue
				}
				cur, ok, err := s.unchangedFile(ctx, f, lf.ID)
				if err != nil {
					return err
				}
				if !ok || cur.State != c.from || lookOnDisk(lf.Path, cur.RelativePath, dirs) != c.want {
					res.Skipped++
					continue
				}
				if err := s.setFileState(ctx, cur, c.to, by); err != nil {
					return err
				}
				*c.n++
				if c.to == "missing" {
					if err := s.unkeepDeleted(ctx, lf, cur, by); err != nil {
						return err
					}
					if err := s.lookAgainDeleted(ctx, lf, cur, by); err != nil {
						return err
					}
				}
			}
		}
		for _, id := range fix.LookAgain {
			freed, err := s.lookAgainMissing(ctx, lf, byID[id], dirs, by)
			if err != nil {
				return err
			}
			if freed {
				res.LookAgain++
			} else {
				res.Skipped++
			}
		}
		return nil
	})
	if err != nil || len(fix.Remove) == 0 {
		return res, err
	}
	// Removal holds the file lock itself. Each title is looked at again: one
	// whose file came back, or that left this folder, stays.
	var keep []int64
	known := map[int64][]string{}
	for _, id := range uniqueIDs(fix.Remove) {
		places, err := mediafiles.TitleFilePlaces(ctx, db, id)
		if err != nil {
			return res, err
		}
		here := false
		for _, p := range places {
			here = here || p.Root == lf.Path
		}
		_, n, err := s.titleOffDisk(ctx, id, lf.ID, known, map[string][]os.DirEntry{})
		if err != nil {
			return res, err
		}
		if !here || n == 0 {
			res.Skipped++
			continue
		}
		keep = append(keep, id)
	}
	if len(keep) == 0 {
		return res, nil
	}
	out, err := s.RemoveMany(ctx, keep, RemoveChoice{}, true, by)
	res.Removed = out.Applied
	res.NotRemoved = append(res.NotRemoved, out.Protected...)
	for _, f := range out.Failed {
		res.NotRemoved = append(res.NotRemoved, f.Name)
	}
	return res, err
}
