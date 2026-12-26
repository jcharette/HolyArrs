package importer

import (
	"errors"
	"fmt"
	"os"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// putBackHeld brings a movie's old copy back to its spot when an earlier run,
// cut short, had set it aside at recorded and this run places nothing over
// it. It never replaces a file: when the old copy cannot come back it returns
// where the copy waits and why, for the caller to record as a stuck hold.
//
// A spot that is taken needs care, because the old copy's record names that
// path either way. A file there of the old copy's size, as the Library knows
// it or as it waits, may be the old copy itself, and both stay as they are.
// Any other file is not, so the held one is stuck.
func putBackHeld(recorded, spot string, old mediafiles.File) (string, error) {
	if recorded == "" {
		return "", nil
	}
	held := heldFrom([]string{recorded}, old.RelativePath)
	if held == "" {
		return "", nil // not there any more, or another file's place
	}
	_, err := os.Lstat(spot)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := moveFile(held, spot); err != nil {
			return held, err
		}
		return "", nil
	case err != nil:
		return held, err
	}
	// Stat, not Lstat: a link counts with the size of its film, as in the Library.
	if at, err := os.Stat(spot); err == nil {
		if fi, err := os.Stat(held); at.Size() == old.Size || err == nil && at.Size() == fi.Size() {
			return "", nil
		}
	}
	return held, fmt.Errorf("its place %s is taken by another file", spot)
}

// carryHeld keeps the place of an old copy that an earlier run set aside in
// the results this run is about to save. The import row is the only record of
// it, and the run can still stop before it gets to the old copy, such as when
// the Library folder is not there.
func carryHeld(results []mediafiles.PlaceResult, recorded string) []mediafiles.PlaceResult {
	if recorded == "" {
		return results
	}
	if len(results) == 0 {
		results = append(results, mediafiles.PlaceResult{Outcome: "pending", PlacedBy: "none"})
	}
	results[0].HeldAside = recorded
	return results
}

// setAsideBefore are the old copies the earlier try of a show or album import set
// aside.
func setAsideBefore(prior []mediafiles.Import) []string {
	held := []string{}
	for _, imp := range prior {
		for _, r := range imp.Result {
			if r.HeldAside != "" {
				held = append(held, r.HeldAside)
			}
			held = append(held, r.HeldAsideMore...)
		}
	}
	return held
}
