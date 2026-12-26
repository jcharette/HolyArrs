package downloads

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// configFolder is a data folder with HolyArrs's own files in it and a save
// folder for downloads inside it, a setup many people have.
func configFolder(t *testing.T) (dir string, own []string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "config")
	useDataDir(t, dir)
	for _, f := range []string{"holyarrs.db", "holyarrs.key", "backups/one.zip", "plugins/a/plugin", "artwork/1.jpg"} {
		own = append(own, putConfigFile(t, filepath.Join(dir, filepath.FromSlash(f))))
	}
	return dir, own
}

func useDataDir(t *testing.T, dir string) {
	t.Helper()
	importer.SetDataDir(dir)
	t.Cleanup(func() { importer.SetDataDir("") })
}

func putConfigFile(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func isGone(p string) bool {
	_, err := os.Lstat(p)
	return errors.Is(err, os.ErrNotExist)
}

// What a finished job says its files are, with /remote paired to the folder
// that holds the config folder.
var configFolderJobs = []struct {
	name, dir, item string
	gone            bool
}{
	{"a download in the config folder", "/remote/config/downloads/movies", "Film.2024", true},
	{"a download named like one of our folders", "/remote/config/downloads/movies", "backups", true},
	{"the config folder", "/remote", "config", false},
	{"the database", "/remote/config", "holyarrs.db", false},
	{"the backups", "/remote/config", "backups", false},
	{"one backup", "/remote/config/backups", "one.zip", false},
	{"a plugin", "/remote/config/plugins", "a", false},
	{"the save folder", "/remote/config", "downloads", false},
}

func checkConfigFolder(t *testing.T, job string, gone bool, own []string) {
	t.Helper()
	for _, p := range own {
		if isGone(p) {
			t.Errorf("%s went too", p)
		}
	}
	if got := isGone(job); got != gone {
		t.Errorf("%s gone %v, want %v", job, got, gone)
	}
}

func TestRTorrentRemoveWithDownloadsInTheConfigFolder(t *testing.T) {
	for _, c := range configFolderJobs {
		t.Run(c.name, func(t *testing.T) {
			a2Quiet(t)
			dir, own := configFolder(t)
			here := filepath.Dir(dir)
			job := filepath.Join(here, filepath.FromSlash(strings.TrimPrefix(c.dir, "/remote")), c.item)
			if c.gone {
				putConfigFile(t, filepath.Join(job, "Film.mkv"))
			}
			beside := putConfigFile(t, filepath.Join(dir, "downloads", "movies", "Other.2020", "Other.mkv"))
			f := &fakeRTorrent{items: map[string]*rtItem{strings.ToUpper(rtHash): {name: c.item, label: "movies", dir: c.dir, open: 1, state: 1, complete: 1, size: 1, done: 1}}}
			_, m := setup(t)
			e, err := m.engineWith(domain.Downloader{Adapter: "rtorrent", URL: startRTorrent(t, f), AllowLocal: true, Category: "movies",
				PathMap: []domain.PathMap{{Theirs: "/remote", Ours: here}}}, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.Remove(context.Background(), rtHash, true); err != nil {
				t.Fatal(err)
			}
			checkConfigFolder(t, job, c.gone, append(own, beside))
		})
	}
}

func TestAria2RemoveWithDownloadsInTheConfigFolder(t *testing.T) {
	a2Fast(t)
	for _, c := range configFolderJobs {
		t.Run(c.name, func(t *testing.T) {
			a2Quiet(t)
			dir, own := configFolder(t)
			here := filepath.Dir(dir)
			job := filepath.Join(here, filepath.FromSlash(strings.TrimPrefix(c.dir, "/remote")), c.item)
			if c.gone {
				putConfigFile(t, job)
			}
			beside := putConfigFile(t, filepath.Join(dir, "downloads", "movies", "Other.mkv"))
			f := &fakeAria2{}
			f.put(&a2Job{status: "complete", errCode: "0", hash: rtHash, dir: c.dir, name: c.item, total: 10, done: 10,
				files: []a2FakeFile{{path: c.dir + "/" + c.item, length: 10, done: 10}}})
			_, m := setup(t)
			e, err := m.engineWith(domain.Downloader{Adapter: "aria2", URL: startAria2(t, f), AllowLocal: true,
				PathMap: []domain.PathMap{{Theirs: "/remote", Ours: here}}}, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.Remove(context.Background(), rtHash, true); err != nil {
				t.Fatal(err)
			}
			checkConfigFolder(t, job, c.gone, append(own, beside))
		})
	}
}

func TestBuiltInDirectRemoveWithDownloadsInTheConfigFolder(t *testing.T) {
	for _, c := range []struct {
		name, at string
		gone     bool
	}{
		{"a download in the config folder", "downloads/movies/Film.mkv", true},
		{"one backup", "backups/one.zip", false},
		{"the database", "holyarrs.db", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a2Fast(t)
			dir, _ := configFolder(t)
			job := filepath.Join(dir, filepath.FromSlash(c.at))
			putConfigFile(t, job)
			f := &fakeAria2{}
			f.put(&a2Job{gid: "00000000000000d1", status: "complete", errCode: "0", dir: "/remote/config", total: 1, done: 1,
				files: []a2FakeFile{{path: "/remote/config/" + c.at, length: 1, done: 1}}})
			e := NewBuiltInDirect(startAria2(t, f), "", nil)
			e.PathMap = []domain.PathMap{{Theirs: "/remote", Ours: filepath.Dir(dir)}}
			e.Keep = func(context.Context) ([]string, error) { return nil, nil }
			if err := e.Remove(context.Background(), "00000000000000d1", true); (err == nil) != c.gone {
				t.Errorf("remove: %v", err)
			}
			if got := isGone(job); got != c.gone {
				t.Errorf("gone %v, want %v", got, c.gone)
			}
		})
	}
}

// The database's own folder is the config folder here, as in the program.
func TestClearFinishedWithDownloadsInTheConfigFolder(t *testing.T) {
	const rel = "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS"
	for _, c := range []struct {
		name, at string
		gone     bool
	}{
		{"a download in the config folder", "downloads/tv/" + rel, true},
		{"a folder of ours", "plugins/" + rel, false},
		{"straight in the config folder", rel, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, m, id, spy := usenetDownload(t)
			useDataDir(t, w.s.Dir())
			m.SavePath = w.s.Dir()
			job := filepath.Join(w.s.Dir(), filepath.FromSlash(c.at))
			putConfigFile(t, filepath.Join(job, "Dune.mkv"))
			spy.content = job
			m.ClearFinished(context.Background(), id)
			if got := isGone(job); got != c.gone {
				t.Errorf("gone %v, want %v", got, c.gone)
			}
		})
	}
}

// History says the files stayed when they did.
func TestKeepFilesWhyWithDownloadsInTheConfigFolder(t *testing.T) {
	w, m, id, eng := seededDownload(t, "rtorrent", `{}`, Job{})
	useDataDir(t, w.s.Dir())
	dr := domain.Downloader{ID: w.download(t, id).DownloaderID, Name: "rTorrent", Protocol: "torrent"}
	for at, kept := range map[string]bool{"downloads/movies/Film": false, "downloads/movies/plugins": false, "backups": true, "artwork/x": true, ".": true} {
		j := eng.jobs[0]
		j.ContentPath = filepath.Join(w.s.Dir(), filepath.FromSlash(at))
		eng.jobs[0] = j
		if why := m.keepFilesWhy(context.Background(), eng, dr, j); (why != "") != kept || kept && !strings.Contains(why, nearOwnData) {
			t.Errorf("%s: %q", at, why)
		}
	}
}
