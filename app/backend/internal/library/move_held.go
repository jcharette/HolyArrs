package library

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// lookAtHeld finds the title's Recently deleted copies that go along (d.held)
// and those of them this try still has to place (d.place). One that is gone
// from disk is left out. conflict says why the move must be refused; every copy
// is looked at first, so those an earlier try moved can go back.
func (s *Service) lookAtHeld(ctx context.Context, p MovePlan, d *placed, before *moveNotes) (conflict string, err error) {
	steps, taken, err := s.heldSteps(ctx, p)
	if err != nil {
		return "", err
	}
	for _, st := range steps {
		noted := d.again && slices.ContainsFunc(before.Held, func(h MoveStep) bool { return h.To == st.To })
		src, err := os.Lstat(st.From)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		dst, _ := os.Lstat(st.To)
		switch {
		case src != nil:
			if !src.Mode().IsRegular() && src.Mode()&os.ModeSymlink == 0 {
				continue
			}
			st.size = src.Size()
			if dst != nil && dst.Size() != src.Size() {
				conflict = cmp.Or(conflict, st.To+" already exists and is a different file; HolyArrs never replaces it")
			} else if dst != nil && !d.again {
				d.heldThere = append(d.heldThere, st.To)
			}
			d.place = append(d.place, st)
		case dst != nil && !dst.IsDir() && d.again && d.mine(st) && noted:
			// The try that was cut off moved it: it goes back when this one stops.
			st.size = dst.Size()
			d.gone = append(d.gone, st)
		case dst == nil && noted:
			// Its folder stays until the Library follows: without it the drive is away.
			if err := titleThere(filepath.Dir(st.From)); err != nil {
				return "", err
			}
			continue
		default:
			continue // gone from disk
		}
		if taken[st.FileID] {
			conflict = cmp.Or(conflict, "Recently deleted in the new Library folder already has "+st.To+"; delete or restore one of the two first")
		}
		d.held = append(d.held, st)
	}
	return conflict, nil
}

// heldCopiesToMove says the main Version of a title has Recently deleted
// copies on disk that can follow it to Library folder to. When the old folder
// is gone, not mounted or look-only, or the copies are, nothing can follow and
// the Version just points at the new folder.
func (s *Service) heldCopiesToMove(ctx context.Context, titleID int64, to mediafiles.LibraryFolder) bool {
	db := s.Store.Read()
	vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ? AND is_main = 1", titleID)
	if err != nil || len(vs) == 0 || vs[0].LibraryFolderID == to.ID {
		return false
	}
	var from mediafiles.LibraryFolder
	if database.Get(ctx, db, "library_folders", vs[0].LibraryFolderID, &from) != nil || from.LookOnly {
		return false
	}
	steps, _, err := s.heldSteps(ctx, MovePlan{VersionID: vs[0].ID, fromRoot: from.Path, toRoot: to.Path, toID: to.ID})
	return err == nil && slices.ContainsFunc(steps, func(st MoveStep) bool {
		_, err := os.Lstat(st.From)
		return err == nil
	})
}

// inside says a step stays in its two Library folders. A held link is moved as
// the link itself, so only the folder it is in counts.
func (st MoveStep) inside(p MovePlan) bool {
	from, to := st.From, st.To
	if st.held {
		from, to = filepath.Dir(from), filepath.Dir(to)
	}
	return importer.InsideReal(p.fromRoot, from) && importer.InsideReal(p.toRoot, to)
}

// madeFolder is the folder a move makes before its first file, which shows
// later that the new drive is there: the title's, or for a title with only
// Recently deleted copies the one the first of them goes to.
func madeFolder(p MovePlan, d *placed) string {
	if len(p.Steps) == 0 && len(d.held) > 0 {
		return filepath.Dir(d.held[0].To)
	}
	return p.ToDir
}

// drivesThere fails while a drive of a move that was cut off is away.
func (n *moveNotes) drivesThere() error {
	if n.Made != "" { // only held copies: nothing else has to be in the two folders, and lookAtHeld looks at the old one
		return titleThere(n.Made)
	}
	return cmp.Or(driveThere(n.Plan.fromRoot), driveThere(n.Plan.toRoot), titleThere(n.Plan.ToDir))
}

// clearThere is drivesThere once the Library follows, when the old holding
// folder can be gone already.
func (n *moveNotes) clearThere() error {
	if n.Made != "" {
		return titleThere(n.Made)
	}
	return cmp.Or(driveThere(n.Plan.fromRoot), titleThere(n.Plan.ToDir))
}

// clearHeld clears what held copies leave in the holding folder under root once
// the Library follows: a second copy from a move that was cut off, and the
// folders left empty.
func clearHeld(root string, held []MoveStep) {
	for _, st := range held {
		if st.twice() {
			_ = os.Remove(st.From)
		} else {
			_ = moveFile(st.From, st.To)
		}
		removeEmptyHolding(root, st.From)
	}
}
