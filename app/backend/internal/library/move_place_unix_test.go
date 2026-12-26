//go:build unix

package library

import (
	"os"
	"path/filepath"
	"testing"
)

// HolyArrs may read the old folder but not delete in it: the move says so
// before it copies anything, and works once the rights are right.
func TestMoveNeedsTheRightToDelete(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may delete everywhere")
	}
	w := newShow(t)
	w.twoDisks(nil)
	dir := filepath.Dir(w.at(w.from, w.rels[2]))
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	w.failed(w.move(1), 1, "no right to delete files in "+dir)
	if len(w.copied) != 0 {
		t.Errorf("copied %v before it said no", w.copied)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w.worked(w.move(2))
}
