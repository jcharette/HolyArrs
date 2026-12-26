package library

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// undoMove puts the Files a failed move already moved (done) back where they
// were. The Library still has them in the old folder, so the title stays
// whole there and the move can be tried again. It returns err, why the move
// failed, with any File that could not go back named after it.
func undoMove(p MovePlan, done []MoveStep, err error) error {
	var stuck []string
	known := len(p.Steps)
	for _, st := range done {
		if !st.held {
			known--
		}
	}
	gone := unreachable(p.FromDir, known) // the title's old folder stays until the Library follows
	for i := len(done) - 1; i >= 0; i-- {
		var back error
		why := gone
		if done[i].held { // its folder is another one, which stays as long
			why = unreachable(filepath.Dir(done[i].From), 0)
		}
		if why != "" {
			// Its drive is gone: a file put back now would be hidden under it.
			back = errors.New(why)
		} else {
			back = moveFile(done[i].To, done[i].From)
		}
		if back != nil {
			stuck = append(stuck, fmt.Sprintf("%s (%v)", done[i].To, back))
		}
	}
	if p.ToDir != p.toRoot {
		removeEmptyTree(p.ToDir)
	}
	if n := len(stuck); n > 0 {
		if n > 3 { // a whole season would fill the screen
			stuck = append(stuck[:3], fmt.Sprintf("and %d more", n-3))
		}
		return fmt.Errorf("%w; these files could not be put back: %s", err, strings.Join(stuck, ", "))
	}
	return err
}
