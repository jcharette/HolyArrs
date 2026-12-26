package importer

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/files"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
)

func useDataDir(t *testing.T, dir string) {
	t.Helper()
	old := dataDir()
	SetDataDir(dir)
	t.Cleanup(func() { SetDataDir(old) })
}

func TestOwnData(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, "apps", "config")
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	for _, d := range []string{at("apps", "config", "backups"), at("apps", "config", "plugins", "one", "1.0"),
		at("apps", "config", "downloads", "tv", "Show"), at("apps", "configs", "Show"), at("downloads", "tv", "backups")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(data, "holyarrs.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.EnvKeyFile, at("keys", "holyarrs.key"))
	for _, c := range []struct {
		p    string
		want bool
	}{
		{at("keys"), true},
		{at("keys", "holyarrs.key"), true},
		{at("keys", "Show"), false},
		{at("Keys-of-others"), false},
		{at("apps", "config", ".restore-1", "holyarrs.db"), true},
		{at("apps", "config", "downloads", "tv", "Show"), false},
		{at("apps", "config", "downloads", "tv", "Show", "ep.mkv"), false},
		{at("apps", "config", "downloads", "plugins"), false},
		{at("downloads", "tv", "backups"), false},
		{at("downloads", "tv"), false},
		{at("apps", "configs", "Show"), false},
		{at("not", "there"), false},
		{data, true},
		{at("apps"), true},
		{base, true},
		{at("apps", "config", "holyarrs.db"), true},
		{at("apps", "config", "backups"), true},
		{at("apps", "config", "backups", "a.zip"), true},
		{at("apps", "config", "plugins", "one", "1.0"), true},
		{at("apps", "config", "downloads"), true},
		{at("apps", "config", "downloads", "..", "backups", "a.zip"), true},
	} {
		useDataDir(t, data)
		if got := OwnData(c.p); got != c.want {
			t.Errorf("OwnData(%s) = %v, want %v", c.p, got, c.want)
		}
		SetDataDir("")
		if OwnData(c.p) {
			t.Errorf("OwnData(%s) without a data folder", c.p)
		}
	}
}

func TestOwnDataFollowsLinks(t *testing.T) {
	real, link := linkedDir(t)
	data := filepath.Join(real, "config")
	away := filepath.Join(t.TempDir(), "nas", "holyarrs-backups")
	for _, d := range []string{filepath.Join(data, "logs"), filepath.Join(data, "downloads", "Show"), filepath.Join(away, "old")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plugins := filepath.Join(t.TempDir(), "ssd", "plugins")
	if err := os.MkdirAll(filepath.Join(plugins, "one", "1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(t.TempDir(), "secrets")
	if err := os.MkdirAll(filepath.Join(keys, "Show"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keys, "my.key"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for n, to := range map[string]string{"backups": away, "plugins": plugins, secrets.KeyFile: filepath.Join(keys, "my.key")} {
		if err := os.Symlink(to, filepath.Join(data, n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		p    string
		want bool
	}{
		{filepath.Join(link, "config"), true},
		{filepath.Join(link, "config", "logs", "holyarrs.log"), true},
		{filepath.Join(link, "config", "downloads", "Show"), false},
		{away, true},
		{filepath.Dir(away), true},
		{filepath.Join(away, "a.zip"), true},
		{filepath.Join(filepath.Dir(away), "Show"), false},
		{filepath.Join(away, "downloads", "Show"), false}, // a share that holds downloads too
		{filepath.Join(plugins, "one", "1.0"), true},
		{keys, true},
		{filepath.Join(keys, "my.key"), true},
		{filepath.Join(keys, "Show"), false},
		{filepath.Join(filepath.Dir(plugins), "movies", "Film"), false},
	} {
		useDataDir(t, data)
		if got := OwnData(c.p); got != c.want {
			t.Errorf("OwnData(%s) = %v, want %v", c.p, got, c.want)
		}
		SetDataDir(filepath.Join(link, "config"))
		if got := OwnData(c.p); got != c.want {
			t.Errorf("OwnData(%s) with the data folder behind a link = %v, want %v", c.p, got, c.want)
		}
	}
}

// A copy with the same lock file stands in for the data folder seen through
// another mount (/mnt/user next to /mnt/cache on Unraid), and hard links for
// single files of ours seen there.
func TestOwnDataThroughAnotherMount(t *testing.T) {
	data, share := filepath.Join(t.TempDir(), "config"), t.TempDir()
	again := filepath.Join(share, "appdata", "holyarrs")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, d := range []string{data, again} {
		for _, f := range []string{files.LockFile, "holyarrs.db", "backups/a.zip", "downloads/tv/Show/ep.mkv"} {
			p := filepath.Join(d, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(filepath.Join(d, files.LockFile), when, when); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(t.TempDir(), "my.key")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.EnvKeyFile, key)
	for _, d := range []string{filepath.Join(share, "keys"), filepath.Join(share, "movies", "Film")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(key, filepath.Join(share, "keys", "my.key")); err != nil {
		t.Skip("hard links not available here:", err)
	}
	useDataDir(t, data)
	for p, want := range map[string]bool{
		again: true, filepath.Dir(again): true, filepath.Join(again, "backups"): true, filepath.Join(again, "backups", "a.zip"): true,
		filepath.Join(again, "holyarrs.db"): true, filepath.Join(again, "downloads", "tv", "Show"): false,
		filepath.Join(share, "keys"): true, filepath.Join(share, "keys", "my.key"): true, filepath.Join(share, "movies", "Film"): false,
	} {
		if got := OwnData(p); got != want {
			t.Errorf("OwnData(%s) = %v, want %v", p, got, want)
		}
	}
}

// Every folder cmd/holyarrs names in the data folder is in ownFolders.
func TestOwnFoldersIsComplete(t *testing.T) {
	sources, _ := filepath.Glob(filepath.Join("..", "..", "cmd", "holyarrs", "*.go"))
	if len(sources) == 0 {
		t.Fatal("no source files found")
	}
	re := regexp.MustCompile(`Join\(c\.ConfigDir, "([^"]+)"`)
	n := 0
	for _, f := range sources {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if n++; !slices.Contains(ownFolders, m[1]) {
				t.Errorf("%s makes %q in the data folder, but ownFolders does not name it", filepath.Base(f), m[1])
			}
		}
	}
	if n == 0 {
		t.Error("found no folder at all; the pattern no longer fits the code")
	}
}
