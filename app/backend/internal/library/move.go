package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// MoveStep is one File in a move plan.
type MoveStep struct {
	FileID int64  `json:"file_id"`
	Origin string `json:"origin"`
	From   string `json:"from"`
	To     string `json:"to"`
	size   int64  // as the Library knows it
	held   bool   // a Recently deleted copy, or a subtitle kept with it
}

// MovePlan is the dry run of moving a Version to another Library folder.
type MovePlan struct {
	VersionID int64      `json:"version_id"`
	FromDir   string     `json:"from_folder"`
	ToDir     string     `json:"to_folder"`
	Steps     []MoveStep `json:"steps"`
	// Blocked says why the move cannot be applied. Files found by a rescan
	// move with the rest: they sit inside the Version folder and pass the
	// same checks.
	Blocked string `json:"blocked,omitempty"`
	// ToFolderName is the Version's folder in the new Library folder: ""
	// when that folder is flat, a movie folder when a flat movie moves
	// into one that is not.
	ToFolderName     string `json:"to_folder_name"`
	fromRoot, toRoot string
	toID             int64 // the new Library folder
	heldOnly         bool  // from Edit: a title with no files left, whose folder stays as it is
}

// folderKindOf is the Library folder kind a Title kind lives in, with the
// error for a folder of another kind.
func folderKindOf(kind string) (string, error) {
	switch kind {
	case "show":
		return "show", ErrNotShowFolder
	case "artist":
		return "music", ErrNotMusicFolder
	}
	return "movie", ErrNotMovieFolder
}

// PlanMove works out moving a Title's main Version into another Library
// folder (other Versions keep their own folders). Nothing on disk changes.
func PlanMove(ctx context.Context, db database.Querier, lister database.Lister, titleID, folderID int64) ([]MovePlan, error) {
	var to mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", folderID, &to); err != nil {
		return nil, ErrNoFolder
	}
	var t mediafiles.Title
	if err := database.Get(ctx, db, "titles", titleID, &t); err != nil {
		return nil, err
	}
	if want, wrong := folderKindOf(t.Kind); to.Kind != want {
		return nil, wrong
	}
	if to.LookOnly {
		return nil, mediafiles.ErrLookOnly
	}
	vs, err := database.Select[mediafiles.Version](ctx, lister, "versions", "title_id = ? AND is_main = 1 ORDER BY id", titleID)
	if err != nil {
		return nil, err
	}
	var out []MovePlan
	for _, v := range vs {
		if v.LibraryFolderID == folderID {
			continue
		}
		from, fromLib, err := versionFolder(ctx, db, v)
		if err != nil {
			return nil, err
		}
		folder, err := moveFolderName(ctx, lister, t, v, to)
		if err != nil {
			return nil, err
		}
		p := MovePlan{VersionID: v.ID, FromDir: from, ToDir: filepath.Join(to.Path, filepath.FromSlash(folder)), ToFolderName: folder, Steps: []MoveStep{},
			fromRoot: fromLib.Path, toRoot: to.Path, toID: to.ID}
		if fromLib.LookOnly {
			p.Blocked = mediafiles.ErrLookOnly.Error()
			out = append(out, p)
			continue
		}
		if folder != "" {
			// Every Version has a folder of its own in a Library folder.
			used, err := database.Select[mediafiles.Version](ctx, lister, "versions", "library_folder_id = ? AND id <> ? AND lower(folder_name) = lower(?)", to.ID, v.ID, folder)
			if err != nil {
				return nil, err
			}
			if len(used) > 0 {
				p.Blocked = ErrVersionFolder.Error()
				out = append(out, p)
				continue
			}
		}
		files, err := database.Select[mediafiles.File](ctx, lister, "files", "version_id = ? AND state = 'present' ORDER BY id", v.ID)
		if err != nil {
			return nil, err
		}
		found := 0
		for _, f := range files {
			// A File's path is relative to its Library folder; what is moved is
			// its place inside the Version folder.
			rel, err := filepath.Rel(p.FromDir, filepath.Join(fromLib.Path, filepath.FromSlash(f.RelativePath)))
			if err != nil || !filepath.IsLocal(rel) {
				p.Blocked = "a File path leaves its Version folder: " + f.RelativePath
				continue
			}
			if folder == "" && v.FolderName != "" && strings.ContainsAny(filepath.ToSlash(rel), "/") {
				// Into a flat folder only the files at the top of the movie
				// folder go; one in a subfolder would lose its place.
				p.Blocked = "a File sits in a subfolder of the movie folder (" + f.RelativePath + "); a flat Library folder keeps only files at its top"
				continue
			}
			step := MoveStep{FileID: f.ID, Origin: f.Origin, From: filepath.Join(p.FromDir, rel), To: filepath.Join(p.ToDir, rel), size: f.Size}
			if !importer.InsideReal(p.fromRoot, step.From) || !importer.InsideReal(p.toRoot, step.To) {
				p.Blocked = "a link leads a File outside its Library folder"
				continue
			}
			p.Steps = append(p.Steps, step)
		}
		if found > 0 && p.Blocked == "" {
			p.Blocked = fmt.Sprintf("%d files were found in the folder, not imported or adopted; HolyArrs never moves those", found)
		}
		out = append(out, p)
	}
	return out, nil
}

// handleMove plans a move (apply false) or carries it out (apply true).
func (s *Service) handleMove(ctx context.Context, r *jobs.Run) error {
	if r.Job.Subject == nil || r.Job.Subject.Type != "title" {
		return errors.New("move_title needs a title subject")
	}
	titleID := r.Job.Subject.ID
	fid, _ := r.Job.Params["library_folder_id"].(float64)
	apply, _ := r.Job.Params["apply"].(bool)
	heldOnly, _ := r.Job.Params["held_only"].(bool)
	if apply {
		// The real move takes the file lock before it reads the plan, as
		// imports, renames and deletes do. Without it an upgrade could set
		// a file aside, or a rename change its name, between the plan and
		// the move, and the move would act on a stale path.
		unlock := s.Store.LockFiles()
		defer unlock()
	}
	db := s.Store.Read()
	plans, err := PlanMove(ctx, db, db, titleID, int64(fid))
	if err != nil {
		return err
	}
	files := 0
	for _, p := range plans {
		files += len(p.Steps)
	}
	if !apply {
		r.SetResult(map[string]any{"dry_run": true, "plans": plans, "files": files})
		s.Emit(ctx, &domain.Event{Actor: JobActor(r), Kind: domain.EventTitleMovePlanned, TitleID: &titleID, JobID: &r.Job.ID,
			Summary: fmt.Sprintf("Planned moving %d files to another Library folder (dry run)", files),
			Data:    map[string]any{"plans": plans}, GroupKey: GroupKey(titleID)})
		return nil
	}
	for _, p := range plans {
		if p.Blocked != "" {
			return jobError{code: "blocked", msg: p.Blocked}
		}
	}
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", int64(fid), &lf); err != nil {
		return err
	}
	// A try that was cut off left its notes. This one may run before the drives
	// are back: then it waits minutes for them, not seconds.
	before := readNotes(r.Job.Result)
	if before == nil {
		if err := s.afterCutOff(ctx, r, lf.Path); err != nil {
			return err
		}
	}
	wait := func(err error) error {
		if before != nil {
			return r.Later(err)
		}
		return err
	}
	if h := CheckFolder(lf.Path, nil); !h.Usable() {
		return wait(jobError{code: "folder_unusable", msg: (&FolderError{Health: h}).Error()})
	}
	if err := importer.FolderThere(ctx, db, lf); err != nil {
		return wait(err)
	}
	// How far it got is written down, and once every File is over the move is
	// finished, also while the app stops.
	done := context.WithoutCancel(ctx)
	moved, others, missing, left := 0, 0, 0, []string{}
	for _, p := range plans {
		p.heldOnly = heldOnly
		d, err := s.lookAhead(ctx, p, before)
		if errors.As(err, &jobError{}) && !d.stuck {
			_ = r.SaveResult(done, map[string]any{}) // refused, and all is back
		}
		if err != nil {
			return wait(err)
		}
		missing += d.missing
		folder := madeFolder(p, d)
		undo := func(err error) error {
			away := titleThere(folder) // the new drive went away: the notes keep others out of its folder
			err = d.undo(p, err)
			if away == nil && !d.stuck {
				_ = r.SaveResult(done, map[string]any{})
			}
			return err
		}
		// The queue writes the Job's row again for each file, so the Steps
		// follow once they are over.
		notes := moveNotes{Plan: p, FromRoot: p.fromRoot, ToRoot: p.toRoot, There: d.there, Held: d.held, HeldThere: d.heldThere}
		notes.Plan.Steps = nil
		if len(p.Steps) == 0 && len(d.held) > 0 {
			notes.Made = folder
		}
		if len(p.Steps)+len(d.held) > 0 { // a title without files gets no folder
			if err := os.MkdirAll(folder, 0o777); err != nil {
				return undo(err)
			}
			_ = r.SaveResult(done, notes.result())
		}
		// The title's Recently deleted copies go along: the Library looks for
		// them in the holding folder of the Library folder the title is in.
		for _, st := range slices.Concat(p.Steps, d.place) {
			if r.Stopping() {
				return ctx.Err() // the Job runs again after the start and goes on from here
			}
			if !st.inside(p) {
				return undo(jobError{code: "blocked", msg: "a link leads a File outside its Library folder"})
			}
			if err := d.put(st); err != nil {
				return undo(fmt.Errorf("moving %s: %w", st.From, err))
			}
			if st.held {
				continue
			}
			moved++
			_ = r.Progress(done, float64(moved)/float64(max(files, 1)), "moved "+filepath.Base(st.To))
		}
		if err := d.ready(); err != nil {
			return undo(err)
		}
		notes.Over = true
		if notes.Plan.Steps = p.Steps; len(p.Steps)+len(d.held) > 0 {
			_ = r.SaveResult(done, notes.result())
		}
		err = s.Store.Write(done, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE versions SET library_folder_id = ?, folder_name = ?, updated_at = ?, updated_by = ? WHERE id = ?",
				int64(fid), p.ToFolderName, database.FormatTime(s.now()), ActorText(JobActor(r)), p.VersionID)
			if err != nil {
				return err
			}
			// A File's path is relative to its Library folder: a movie that
			// gets or loses its folder has its paths follow.
			for _, st := range p.Steps {
				rel, err := filepath.Rel(p.toRoot, st.To)
				if err != nil || !filepath.IsLocal(rel) {
					return fmt.Errorf("moved %s outside the Library folder", st.To)
				}
				if _, err := tx.Exec("UPDATE files SET relative_path = ? WHERE id = ?", filepath.ToSlash(rel), st.FileID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return undo(err)
		}
		stay := d.finish()
		clearHeld(p.fromRoot, d.held)
		if heldOnly {
			left = append(left, stay...)
			continue
		}
		o, l := clearOld(p, stay, false)
		others, left = others+o, append(left, l...)
	}
	if len(plans) == 0 {
		// Already there: nothing to do, or a try that was cut off after the
		// Library was written left the old folder to clear.
		if before == nil || len(before.Plan.Steps) == 0 && !before.Over {
			r.SetResult(map[string]any{"dry_run": false, "plans": plans, "files": 0, "other_files": 0, "left": left})
			return nil
		}
		if err := before.clearThere(); err != nil {
			return wait(err)
		}
		moved = len(before.Plan.Steps)
		if !heldOnly {
			others, left = clearOld(before.Plan, left, true)
		}
		clearHeld(before.Plan.fromRoot, before.Held)
	}
	summary := fmt.Sprintf("Moved %d files to Library folder %s", moved, lf.Label)
	if len(left) > 0 {
		summary = fmt.Sprintf("Moved %d files to Library folder %s; still in the old folder: %d", moved, lf.Label, len(left))
	}
	s.Emit(done, &domain.Event{Actor: JobActor(r), Kind: domain.EventTitleMoved, TitleID: &titleID, JobID: &r.Job.ID,
		Summary: summary, Data: map[string]any{"plans": plans}, GroupKey: GroupKey(titleID)})
	// Saved now, over the notes: when the app stops at this moment the Job runs
	// once more, and has nothing left to do.
	_ = r.SaveResult(done, map[string]any{"dry_run": false, "plans": plans, "files": moved, "other_files": others, "left": left})
	if missing > 0 {
		// A scan called them missing while the title was split. Look again.
		_, _, _ = s.Queue.Enqueue(done, KindRescanTitle, &domain.Subject{Type: "title", ID: titleID}, nil,
			KindRescanTitle+":"+strconv.FormatInt(titleID, 10), JobActor(r))
	}
	return nil
}

// Move queues a move of a Title to another Library folder: a dry run, or
// the real move when apply is true.
func (s *Service) Move(ctx context.Context, titleID, folderID int64, apply bool, by domain.Actor) (int64, error) {
	plans, err := PlanMove(ctx, s.Store.Read(), s.Store.Read(), titleID, folderID)
	if err != nil {
		return 0, err
	}
	if apply {
		// Say it now, in the answer, instead of failing a job nobody watches.
		for _, p := range plans {
			if p.Blocked != "" {
				return 0, fmt.Errorf("%w: %s", ErrMoveBlocked, p.Blocked)
			}
		}
	}
	id, _, err := s.Queue.Enqueue(ctx, KindMoveTitle, &domain.Subject{Type: "title", ID: titleID},
		map[string]any{"library_folder_id": folderID, "apply": apply, "by_hand": true}, moveKey(titleID, apply), by)
	return id, err
}

// moveRest moves what is still in a Version folder after its Files moved,
// as a whole-folder move would. It never replaces a file; one it cannot
// move stays where it is and is listed, after those in stay.
func moveRest(p MovePlan, stay []string) (int, []string) {
	n, left := 0, stay
	_ = filepath.WalkDir(p.FromDir, func(from string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || slices.Contains(stay, from) {
			return nil
		}
		rel, err := filepath.Rel(p.FromDir, from)
		if err != nil || !filepath.IsLocal(rel) {
			return nil
		}
		to := filepath.Join(p.ToDir, rel)
		if !importer.InsideReal(p.fromRoot, from) || !importer.InsideReal(p.toRoot, to) {
			left = append(left, from)
			return nil
		}
		if err := moveFile(from, to); err != nil {
			left = append(left, from)
			return nil
		}
		n++
		return nil
	})
	return n, left
}

// ErrMoveBlocked starts the answer when a move cannot be done.
var ErrMoveBlocked = errors.New("can't move the files")

// jobError is a Job failure with a code.
// A final one is never tried again.
type jobError struct {
	code, msg string
	final     bool
}

func (e jobError) Error() string { return e.msg }
func (e jobError) Code() string  { return e.code }
func (e jobError) Final() bool   { return e.final }

// Hooks tests replace: the same-disk link, the no-replace rename, the
// cross-disk copy and the free-space check.
var (
	linkFile   = os.Link
	renameFile = importer.RenameNoReplace
	copyFile   = importer.CopyNoReplace
	checkSpace = importer.CheckSpace
	freeSpace  = importer.FreeSpace
	// caseCrash lets tests stop a case-only rename between its two steps.
	caseCrash func() error
	// openToRead opens a file to read its content (tests count the reads).
	openToRead = os.Open
)

// caseTempSuffix marks the file of a case-only rename between its two
// renames; moveFile finishes it on the next try.
const caseTempSuffix = ".holyarrs-case"

type preparedFileProof struct {
	value string
	info  os.FileInfo
	link  bool
}

// linkTarget returns where name points when name is a symlink, as an
// absolute path.
func linkTarget(name string) (string, os.FileInfo, bool) {
	fi, err := os.Lstat(name)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return "", nil, false
	}
	target, err := os.Readlink(name)
	if err != nil {
		return "", nil, false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(name), target)
	}
	return target, fi, true
}

// moveLink moves a symlink by making it again at to and removing from. The
// file it points to is never opened: on a streaming mount that would read
// the whole file. It never replaces anything at to.
func moveLink(from, to, target string, src os.FileInfo) error {
	if dst, err := os.Lstat(to); err == nil {
		if os.SameFile(src, dst) {
			// One entry under two spellings (a case-only rename).
			return os.Rename(from, to)
		}
		if have, _, ok := linkTarget(to); ok && have == target {
			return os.Remove(from)
		}
		return fmt.Errorf("%s already exists and is a different file; HolyArrs never replaces it", to)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	if err := os.Symlink(target, to); err != nil {
		return err
	}
	return os.Remove(from)
}

// prepareFileProof records how a cut-off move knows its file again: the size
// and modification time (a link: where it points). A rename and a hard link
// keep both, and a copy is given the old time, so the file is never read.
func prepareFileProof(name string) (preparedFileProof, error) {
	if target, fi, ok := linkTarget(name); ok {
		return preparedFileProof{value: "link:" + target, info: fi, link: true}, nil
	}
	fi, err := os.Stat(name)
	if err != nil {
		return preparedFileProof{}, err
	}
	if !fi.Mode().IsRegular() {
		return preparedFileProof{}, fmt.Errorf("%s is not a plain file", name)
	}
	return preparedFileProof{value: statProof(fi), info: fi}, nil
}

// statProof is a file's size and modification time in whole seconds, so a
// disk that keeps coarser times still matches.
func statProof(fi os.FileInfo) string {
	return "stat:" + strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().Unix(), 10)
}

func fileProof(name string) (string, error) {
	p, err := prepareFileProof(name)
	return p.value, err
}

// proofMatches reports whether name is the file a step recorded. Steps from
// earlier versions hold the size and a SHA-256 of the content; those are
// still read in full, only when such a step is finished.
func proofMatches(name, proof string) bool {
	if strings.HasPrefix(proof, "stat:") {
		fi, err := os.Stat(name)
		return err == nil && fi.Mode().IsRegular() && statProof(fi) == proof
	}
	if proof == "" || strings.HasPrefix(proof, "link:") {
		return false
	}
	f, err := openToRead(name)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return err == nil && strconv.FormatInt(n, 10)+":"+hex.EncodeToString(h.Sum(nil)) == proof
}

func proofSourceUnchanged(name string, p preparedFileProof) bool {
	st, err := os.Stat(name)
	if p.link {
		target, fi, ok := linkTarget(name)
		return ok && os.SameFile(p.info, fi) && p.value == "link:"+target
	}
	return err == nil && os.SameFile(p.info, st) && p.info.Size() == st.Size() && p.info.ModTime().Equal(st.ModTime())
}

// moveFile hardlinks from to to and removes from, renames without replacing
// when hardlinking is unavailable, or on another disk copies it through a
// temp file and then removes from. None ever replaces a file at to. A move cut
// off after the copy finishes cleanly on the next try: a target that is the
// same file, or has the same bytes in full, counts as ours.
func moveFile(from, to string) error {
	return moveFileWithProof(from, to, "", os.Remove)
}

// moveRecordedFile finishes a move whose exact source and destination were
// durably recorded before the disk changed. That record is the proof that an
// existing destination belongs to an interrupted move when the source is
// already gone.
func moveRecordedFile(from, to, proof string) error {
	return moveFileWithProof(from, to, proof, os.Remove)
}

// moveFileWithProof hands the old file to drop once the new one is complete.
func moveFileWithProof(from, to, proof string, drop func(string) error) error {
	if from == to {
		return nil
	}
	if target, fi, ok := linkTarget(from); ok {
		return moveLink(from, to, target, fi)
	}
	if strings.EqualFold(from, to) {
		return caseRename(from, to, proof)
	}
	return moveFileDistinctWithProof(from, to, proof, drop)
}

// moveFileDistinct is moveFile for two names that differ by more than case.
func moveFileDistinct(from, to string) error {
	return moveFileDistinctWithProof(from, to, "", os.Remove)
}

func moveFileDistinctWithProof(from, to, proof string, drop func(string) error) error {
	src, err := os.Stat(from)
	if err != nil {
		if dst, derr := os.Stat(to); proof != "" && derr == nil && errors.Is(err, os.ErrNotExist) && dst.Mode().IsRegular() {
			if proofMatches(to, proof) {
				return nil
			}
			return fmt.Errorf("%s is gone and %s does not match the recorded file", from, to)
		}
		return err
	}
	if !src.Mode().IsRegular() {
		return fmt.Errorf("%s is not a plain file", from)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	if dst, err := os.Lstat(to); err == nil {
		if os.SameFile(src, dst) {
			// Two names of one file: from may go only when to is a real
			// second hard link, never when both names reach one entry.
			if n, err := linkCount(to); err != nil || n < 2 || !distinctEntries(from, to) {
				return fmt.Errorf("%s and %s are the same file under two names; HolyArrs leaves it as it is", from, to)
			}
			return drop(from)
		}
		// from is removed next, so a match on the ends alone is not
		// enough: two encodes of one size can share them. This only runs
		// when to already exists, such as after a cut-off move.
		if dst.Mode().IsRegular() && dst.Size() == src.Size() && importer.SameFullContent(from, to) {
			return drop(from)
		}
		return fmt.Errorf("%s already exists and is a different file; HolyArrs never replaces it", to)
	}
	err = linkFile(from, to)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s appeared while moving; HolyArrs never replaces it", to)
	}
	if err == nil {
		return drop(from)
	}
	if rerr := renameFile(from, to); rerr == nil {
		return nil
	} else if errors.Is(rerr, fs.ErrExist) {
		return fmt.Errorf("%s appeared while moving; HolyArrs never replaces it", to)
	}
	if err := checkSpace(filepath.Dir(to), src.Size()); err != nil {
		return err
	}
	if err := copyFile(from, to); err != nil {
		return err
	}
	// The copy keeps the old time, as a rename does; the proof needs it.
	_ = os.Chtimes(to, src.ModTime(), src.ModTime())
	return drop(from)
}

// caseRename changes only the case of a name. On a case-insensitive disk
// from and to are one entry, so it renames through from+caseTempSuffix;
// a run cut off between the two renames is finished by the next one.
func caseRename(from, to, proof string) error {
	if fd, td := filepath.Dir(from), filepath.Dir(to); fd != td {
		ok, err := folderCase(fd, td)
		if err != nil {
			return err
		}
		if ok { // the folders now have the new case: rename the file in it
			from = filepath.Join(td, filepath.Base(from))
			if from == to {
				return nil
			}
		}
	}
	tmp := from + caseTempSuffix
	if _, err := os.Lstat(tmp); err == nil {
		if _, err := os.Lstat(to); err == nil {
			return fmt.Errorf("%s and %s both exist; HolyArrs leaves them for a look", tmp, to)
		}
		if !proofMatches(tmp, proof) {
			return fmt.Errorf("%s does not match the recorded case-only rename", tmp)
		}
		return os.Rename(tmp, to)
	}
	src, err := os.Lstat(from)
	if err != nil {
		if dst, derr := os.Stat(to); proof != "" && derr == nil && errors.Is(err, os.ErrNotExist) && dst.Mode().IsRegular() {
			if proofMatches(to, proof) {
				return nil
			}
			return fmt.Errorf("%s is gone and %s does not match the recorded file", from, to)
		}
		return err
	}
	if !src.Mode().IsRegular() {
		return fmt.Errorf("%s is not a plain file", from)
	}
	dst, err := os.Lstat(to)
	if err != nil {
		// A case-sensitive disk: two different names, a plain move.
		return moveFileDistinctWithProof(from, to, proof, os.Remove)
	}
	if !os.SameFile(src, dst) {
		return fmt.Errorf("%s already exists and is a different file; HolyArrs never replaces it", to)
	}
	if ExactName(to) {
		return nil // already renamed
	}
	if err := os.Rename(from, tmp); err != nil {
		return err
	}
	if caseCrash != nil {
		if err := caseCrash(); err != nil {
			return err // as if the process died here: the next try finishes it
		}
	}
	if err := os.Rename(tmp, to); err != nil {
		if rerr := os.Rename(tmp, from); rerr != nil {
			return fmt.Errorf("%w; the file waits at %s and the next try finishes it", err, tmp)
		}
		return err
	}
	return nil
}

// folderCase gives the folder from (and each parent that differs) the case
// of to, when they are one folder on a case-insensitive disk; each folder
// goes through from+caseTempSuffix and a run cut off between the two
// renames is finished by the next one. It says false when from and to are
// different folders (a case-sensitive disk), and leaves them as they are.
func folderCase(from, to string) (bool, error) {
	if from == to {
		return true, nil
	}
	if filepath.Base(from) == filepath.Base(to) || !strings.EqualFold(filepath.Base(from), filepath.Base(to)) {
		// This folder's own name is right: fix the parents.
		ok, err := folderCase(filepath.Dir(from), filepath.Dir(to))
		return ok, err
	}
	pf, pt := filepath.Dir(from), filepath.Dir(to)
	if pf != pt {
		ok, err := folderCase(pf, pt)
		if err != nil || !ok {
			return ok, err
		}
		from = filepath.Join(pt, filepath.Base(from))
	}
	tmp := from + caseTempSuffix
	if fi, err := os.Lstat(tmp); err == nil && fi.IsDir() {
		if _, err := os.Lstat(to); err == nil {
			return false, fmt.Errorf("%s and %s both exist; HolyArrs leaves them for a look", tmp, to)
		}
		return true, os.Rename(tmp, to)
	}
	src, err := os.Lstat(from)
	if err != nil || !src.IsDir() {
		return false, nil
	}
	dst, err := os.Lstat(to)
	if err != nil || !os.SameFile(src, dst) {
		return false, nil // two folders: the file moves as any other
	}
	if ExactName(to) {
		return true, nil
	}
	if err := os.Rename(from, tmp); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, to); err != nil {
		if rerr := os.Rename(tmp, from); rerr != nil {
			return false, fmt.Errorf("%w; the folder waits at %s and the next try finishes it", err, tmp)
		}
		return false, err
	}
	return true, nil
}

// distinctEntries proves that from and to are two directory entries, not
// one entry reached by two spellings (case, short names, a symlinked or
// junctioned parent). Parents that are different folders hold different
// entries; in one folder both names must be listed literally and differ.
func distinctEntries(from, to string) bool {
	pf, err1 := os.Stat(filepath.Dir(from))
	pt, err2 := os.Stat(filepath.Dir(to))
	if err1 != nil || err2 != nil {
		return false
	}
	if !os.SameFile(pf, pt) {
		return true
	}
	bf, bt := filepath.Base(from), filepath.Base(to)
	if strings.EqualFold(bf, bt) {
		return false
	}
	return ExactName(from) && ExactName(to)
}

// ExactName reports whether p's folder lists p's name with the same case.
func ExactName(p string) bool {
	ents, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.Name() == filepath.Base(p) {
			return true
		}
	}
	return false
}

func moveKey(titleID int64, apply bool) string {
	if apply {
		return "move_title:" + strconv.FormatInt(titleID, 10) + ":apply"
	}
	return "move_title:" + strconv.FormatInt(titleID, 10) + ":dry"
}

// moveFolderName is a Version's folder in the Library folder to: the same
// name, none when to is flat (the files sit at its top), and a new movie
// folder when a movie kept flat moves into a folder that is not.
func moveFolderName(ctx context.Context, db database.Lister, t mediafiles.Title, v mediafiles.Version, to mediafiles.LibraryFolder) (string, error) {
	switch {
	case to.Flat && t.Kind == "movie":
		return "", nil
	case v.FolderName != "":
		return v.FolderName, nil
	}
	ns, err := mediafiles.ReadNaming(ctx, db)
	if err != nil {
		return "", err
	}
	year := 0
	if t.Year != nil {
		year = *t.Year
	}
	return mediafiles.MovieFolder(ns, mediafiles.NameFacts{Title: t.Name, Year: year, TMDB: t.SourceIDs["tmdb"], IMDB: t.SourceIDs["imdb"], Genre: firstGenre(t.Genres)}), nil
}
