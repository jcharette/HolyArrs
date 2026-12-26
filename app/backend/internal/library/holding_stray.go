package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// strayCopy is a Recently deleted copy, or a subtitle held with one, that a
// move which failed or was cancelled took to a new Library folder. The Library
// looks for it in the folder its title is in, home, where nothing is.
type strayCopy struct {
	fileID   int64
	rel      string // its place in both Library folders
	home     mediafiles.LibraryFolder
	root, at string // the new Library folder and the copy in it
	seen     bool   // false: the drive of the new folder is away
	moving   bool   // another move of the title is still to run
}

// strayCopies finds them by what those moves wrote down.
func (s *Service) strayCopies(ctx context.Context) ([]strayCopy, error) {
	ended, err := s.endedMoves(ctx)
	if err != nil {
		return nil, err
	}
	var out []strayCopy
	for _, n := range ended {
		for _, st := range n.Held {
			if slices.Contains(n.HeldThere, st.To) {
				continue
			}
			c := strayCopy{fileID: st.FileID, root: n.ToRoot, at: st.To}
			row, err := s.heldHome(ctx, &c)
			if errors.Is(err, sql.ErrNoRows) {
				continue // restored, or its title is gone
			} else if err != nil {
				return nil, err
			}
			rel, err := filepath.Rel(n.ToRoot, st.To)
			if err != nil || !filepath.IsLocal(rel) || c.home.Path == n.ToRoot {
				continue // the title followed in a later move
			}
			c.rel = filepath.ToSlash(rel)
			if c.rel != row && !slices.Contains(s.Store.HeldSubtitles(ctx, st.FileID, row), c.rel) {
				continue // deleted for good since, or deleted anew
			}
			if _, err := os.Lstat(filepath.Join(c.home.Path, rel)); err == nil {
				continue
			}
			_, err = os.Lstat(st.To)
			if c.seen = err == nil; !c.seen && errors.Is(err, fs.ErrNotExist) && driveThere(n.ToRoot) == nil {
				continue // it is in neither: gone from disk
			}
			out = append(out, c)
		}
	}
	return out, nil
}

// bringStraysHome puts stray copies where the Library looks for them, so they
// are listed and can be restored again, and returns those that cannot go now.
// Call it with the file lock held.
func (s *Service) bringStraysHome(ctx context.Context) ([]strayCopy, error) {
	strays, err := s.strayCopies(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strays, func(c strayCopy) bool {
		to := filepath.Join(c.home.Path, filepath.FromSlash(c.rel))
		if !c.seen || c.moving || c.home.LookOnly {
			return false
		}
		// The folder a copy left stays there, which shows the drive is there too.
		if importer.FolderThere(ctx, s.Store.Read(), c.home) != nil && titleThere(filepath.Dir(to)) != nil {
			return false
		}
		if !importer.InsideReal(c.root, filepath.Dir(c.at)) || !importer.InsideReal(c.home.Path, filepath.Dir(to)) || moveFile(c.at, to) != nil {
			return false
		}
		removeEmptyHolding(c.root, c.at)
		return true
	}), nil
}
