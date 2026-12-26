package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/files"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// placed is what a move to another Library folder has put at its new place.
// The old files go only once the Library is written: on one disk the new file
// is a second name of the old one, on another disk it is a copy. So when the
// move stops, the title is whole in its old folder and the Library is right.
type placed struct {
	both  []twoPlaces
	gone  []MoveStep // the old file is gone: renamed on a disk without hard links, or moved by an earlier try
	again bool       // an earlier try was cut off, so files it made can be there
	there []int64    // the Files that were at their new place before the Job
	held  []MoveStep // the title's Recently deleted copies, which go along after its Files
	place []MoveStep // those of held that are not over yet
	// heldThere are the new places of held copies that were taken before the
	// Job. A video and its subtitles are one File, so its id does not tell.
	heldThere []string
	// tight is one disk behind two mounts without room for the title twice:
	// there each old file goes as soon as its new one is complete.
	tight   bool
	missing int  // how many Files a scan calls missing
	stuck   bool // undo left a file in the new folder
}

// mine says the Job itself makes the new file, in this try or the one that was
// cut off. Only those are ever taken away again.
func (d *placed) mine(st MoveStep) bool {
	if st.held {
		return !slices.Contains(d.heldThere, st.To)
	}
	return !slices.Contains(d.there, st.FileID)
}

// twoPlaces is a file at its new place whose old one is still there.
type twoPlaces struct {
	MoveStep
	was  string // the old file's size and time when it was placed
	made bool   // the Job made the new file, so undo removes it
}

// put puts one file at its new place. there says whether the new drive is still
// there: a file that landed under it is noticed while it can be taken back.
func (d *placed) put(st MoveStep, there func() error) error {
	f := twoPlaces{made: d.mine(st)}
	if src, err := os.Stat(st.From); err == nil {
		st.size, f.was = src.Size(), statProof(src)
	}
	f.MoveStep = st
	kept := d.again && f.made && st.twice()
	if !kept {
		// A rename, a symlink and a change of case take the old name along.
		keep := func(string) error { kept = true; return nil }
		if err := moveFileWithProof(st.From, st.To, "", keep); err != nil && !st.movedBefore() {
			return err
		}
	}
	if !kept {
		d.gone = append(d.gone, st)
		return there()
	}
	if dst, err := os.Lstat(st.To); err != nil || !dst.Mode().IsRegular() || dst.Size() != st.size {
		if f.made {
			_ = os.Remove(st.To)
		}
		return fmt.Errorf("the copy %s is not complete", st.To)
	}
	if err := there(); err != nil {
		d.both = append(d.both, f)
		return err
	}
	if d.tight && f.ready() == nil {
		_ = files.SyncDir(filepath.Dir(st.To))
		f.made = false // a share can report an error after the old file went: undo never takes this one
		if os.Remove(st.From) == nil {
			d.gone = append(d.gone, st)
			return nil
		}
	}
	d.both = append(d.both, f)
	return nil
}

// ready writes the new names to disk and says whether the Library may follow.
func (d *placed) ready() error {
	synced := ""
	for _, f := range d.both {
		if dir := filepath.Dir(f.To); dir != synced {
			synced = dir
			_ = files.SyncDir(dir) // some shares cannot
		}
		if err := f.ready(); err != nil {
			return err
		}
	}
	return nil
}

// undo makes the title whole in its old folder again and returns why the move
// ended.
func (d *placed) undo(p MovePlan, why error) error {
	apart := 0
	for _, f := range d.both {
		if _, err := os.Lstat(f.From); err != nil {
			apart++ // the old one cannot be seen now, so the copy may be all there is
		} else if f.made {
			_ = os.Remove(f.To)
		}
	}
	for _, st := range slices.Concat(p.Steps, d.held) {
		if d.again && d.mine(st) && st.twice() {
			_ = os.Remove(st.To) // from the try that was cut off
		}
	}
	err := undoMove(p, d.gone, why)
	for _, st := range d.held {
		removeEmptyHolding(p.toRoot, st.To)
	}
	d.stuck = apart > 0 || slices.ContainsFunc(d.gone, func(st MoveStep) bool {
		_, err := os.Lstat(st.From)
		return err != nil
	})
	if apart > 0 {
		err = fmt.Errorf("%w; the old folder cannot be reached, so %d copied files stay in %s", err, apart, p.ToDir)
	}
	if len(d.both)+len(d.gone) == 0 && !d.again {
		return err
	}
	// Another try would only meet the same thing after placing them all again.
	return jobError{code: "failed", msg: err.Error(), final: true}
}

// finish removes the old files now that the Library has the new ones, and
// lists those that stay.
func (d *placed) finish() []string {
	left := []string{}
	for _, f := range d.both {
		// Another program may have worked on the new file; the old one stays then.
		if dst, err := os.Lstat(f.To); err == nil && dst.Size() == f.size && f.ready() == nil {
			_ = os.Remove(f.From)
		}
		if _, err := os.Lstat(f.From); !errors.Is(err, fs.ErrNotExist) {
			left = append(left, f.From)
		}
	}
	return left
}

// ready says whether the new file is there and the old one has not changed
// since. An old one that cannot be read any more is no reason to stop: put
// checked the new one.
func (f twoPlaces) ready() error {
	if _, err := os.Lstat(f.To); err != nil {
		return err
	}
	if now, err := fileProof(f.From); err == nil && now != f.was {
		return fmt.Errorf("%s changed while it was copied", f.From)
	}
	return nil
}

// movedBefore says an earlier try that was cut off moved this File: it is gone
// from its old place, and its new one holds a file of the size the Library
// knows.
func (st MoveStep) movedBefore() bool {
	if _, err := os.Lstat(st.From); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	fi, err := os.Stat(st.To)
	return err == nil && fi.Mode().IsRegular() && fi.Size() == st.size
}

// twice says a File the Job made is at both places: a second name of the old
// one, or a copy with its size, time and ends. Any other file at the new place
// is read in full, which takes longer than the copy did.
func (st MoveStep) twice() bool {
	src, err1 := os.Lstat(st.From)
	dst, err2 := os.Lstat(st.To)
	if err1 != nil || err2 != nil || !src.Mode().IsRegular() || !dst.Mode().IsRegular() || statProof(src) != statProof(dst) {
		return false
	}
	if os.SameFile(src, dst) {
		n, err := linkCount(st.To)
		return err == nil && n > 1 && distinctEntries(st.From, st.To)
	}
	return importer.SameContent(st.From, st.To, src.Size())
}

// clearOld empties the old folder once the Library has the new one: the rest
// (artwork, notes, files no rescan knows) follows, so nothing is left behind.
// stay are old files that would not go. again is a try after one that was cut
// off in the middle of this: then old Files can still be there too.
func clearOld(p MovePlan, stay []string, again bool, there func() error) (others int, left []string) {
	left = stay
	if again {
		for _, st := range p.Steps {
			if st.twice() {
				_ = os.Remove(st.From)
			} else {
				_ = moveOver(st.From, st.To, there)
			}
			if _, err := os.Lstat(st.From); !errors.Is(err, fs.ErrNotExist) {
				left = append(left, st.From)
			}
		}
	}
	if p.FromDir == p.fromRoot {
		return 0, left
	}
	if p.ToFolderName != "" {
		others, left = moveRest(p, left, there)
	}
	// A show's season folders and an artist's album folders are left empty
	// too; the old folder goes only when nothing is in it.
	removeIDFiles(p.FromDir) // written again in the new folder
	removeEmptyTree(p.FromDir)
	left = slices.DeleteFunc(left, func(f string) bool { // an ID file went after all
		_, err := os.Lstat(f)
		return errors.Is(err, fs.ErrNotExist)
	})
	return others, left
}

// moveRest moves what is still in a Version folder after its Files moved,
// as a whole-folder move would. It never replaces a file; one it cannot
// move stays where it is and is listed, after those in stay.
func moveRest(p MovePlan, stay []string, there func() error) (int, []string) {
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
		if err := moveOver(from, to, there); err != nil {
			left = append(left, from)
			return nil
		}
		n++
		return nil
	})
	return n, left
}

// moveOver is moveFile while there says the new drive is still there: the old
// file never goes for one that landed under it.
func moveOver(from, to string, there func() error) error {
	if err := there(); err != nil {
		return err
	}
	return moveFileWithProof(from, to, "", func(old string) error {
		if err := there(); err != nil {
			return err
		}
		return os.Remove(old)
	})
}

// moveNotes is what a move writes down in its Job before it places a file, and
// wipes when it has put everything back. A try that finds it follows one that
// was cut off, because the app or the PC went down.
type moveNotes struct {
	Plan     MovePlan `json:"plan"` // with its Steps once every File is over
	FromRoot string   `json:"from"` // the two Library folders
	ToRoot   string   `json:"to"`
	There    []int64  `json:"already"` // as in placed
	// Held are the Recently deleted copies that go along, HeldThere is as in placed.
	Held      []MoveStep `json:"held,omitempty"`
	HeldThere []string   `json:"held_already,omitempty"`
	Made      string     `json:"made,omitempty"` // the folder made first, when only held copies go
	Over      bool       `json:"over,omitempty"` // every file is over, the held ones too
}

func (n moveNotes) result() map[string]any { return map[string]any{"notes": n} }

// readNotes finds the notes in a Job's saved result, nil when there are none.
func readNotes(saved map[string]any) *moveNotes {
	var r struct {
		Notes *moveNotes `json:"notes"`
	}
	if b, err := json.Marshal(saved); err != nil || json.Unmarshal(b, &r) != nil || r.Notes == nil {
		return nil
	}
	r.Notes.Plan.fromRoot, r.Notes.Plan.toRoot = r.Notes.FromRoot, r.Notes.ToRoot
	for i := range r.Notes.Held {
		r.Notes.Held[i].held = true
	}
	return r.Notes
}
