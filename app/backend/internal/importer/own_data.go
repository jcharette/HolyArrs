package importer

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/files"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
)

// ownFolders are the folders HolyArrs uses in its data folder. A new one
// belongs in this list.
var ownFolders = []string{"app", "artwork", "backups", "cards", "certs", "languages", "logs", "plugins", "restore-staged", "themes"}

// OwnData says whether p is part of HolyArrs's own data: it is or holds the data
// folder (SetDataDir) or the key file, sits directly in the data folder, or is
// in one of the folders HolyArrs makes there. Anything deeper in another folder
// is not ours, such as downloads kept in /config/downloads. Links are followed,
// and so are second mounts: in Docker the data folder often shows again inside
// a mounted share.
func OwnData(p string) bool {
	dir := dataDir()
	if dir == "" {
		return false
	}
	p, data := fullPath(p), fullPath(dir)
	own := []string{data, filepath.Join(data, secrets.KeyFile), filepath.Join(data, database.MainFile), filepath.Join(data, database.EventsFile)}
	if k := os.Getenv(secrets.EnvKeyFile); k != "" {
		k = fullPath(k)
		if pathsOverlap(p, k) {
			return true
		}
		own = append(own, k)
	}
	for _, n := range ownFolders {
		own = append(own, filepath.Join(data, n))
	}
	lock, _ := os.Stat(filepath.Join(data, files.LockFile))
	for q, rest := p, ""; ; {
		if fi, _ := os.Stat(filepath.Join(q, files.LockFile)); sameFolder(q, data) || sameLock(fi, lock) {
			first, _, deeper := strings.Cut(rest, string(filepath.Separator))
			return !deeper || strings.HasPrefix(first, ".backup-") || strings.HasPrefix(first, ".restore-") || // half-made backups
				slices.ContainsFunc(ownFolders, func(n string) bool { return strings.EqualFold(n, first) })
		}
		up := filepath.Dir(q)
		if up == q {
			break
		}
		q, rest = up, filepath.Join(filepath.Base(q), rest)
	}
	// p is not in the data folder. It may still hold it, or be, hold or sit in
	// something of ours that is linked or mounted from somewhere else.
	if pathsOverlap(p, data) {
		return true
	}
	var infos []os.FileInfo
	for _, d := range own {
		if fi, err := os.Stat(d); err == nil {
			infos = append(infos, fi)
		}
	}
	ours := func(fi os.FileInfo, err error) bool {
		return err == nil && (sameLock(fi, lock) || slices.ContainsFunc(infos, func(o os.FileInfo) bool { return os.SameFile(o, fi) }))
	}
	up := filepath.Dir(p)
	found := ours(os.Stat(up))
	// Further up, backups doesn't count: it holds hardly any folders, and it is
	// the one people link to a share that may hold their downloads too.
	for _, n := range ownFolders {
		for q := filepath.Dir(up); !found && n != "backups" && q != filepath.Dir(q); q = filepath.Dir(q) {
			found = sameFolder(q, filepath.Join(data, n))
		}
	}
	if !found {
		_ = filepath.WalkDir(p, func(q string, _ fs.DirEntry, err error) error {
			if err == nil && ours(os.Lstat(q)) {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
	}
	return found
}

// sameLock says whether fi is the data folder's lock file, by its times too:
// Unraid shows /mnt/cache and /mnt/user as two disks, so os.SameFile fails.
func sameLock(fi, lock os.FileInfo) bool {
	return fi != nil && lock != nil && fi.Name() == files.LockFile &&
		(os.SameFile(fi, lock) || fi.Size() == lock.Size() && fi.ModTime().Equal(lock.ModTime()))
}

// fullPath is p from the root on, with links followed.
func fullPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return realPath(p)
}

// sameFolder says whether a and b are one place, by path or on disk.
func sameFolder(a, b string) bool {
	if a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b) {
		return true
	}
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}
