package mediaservers

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// realEpisodes is episodeWorld with the episodes' files on disk and the
// Library's own delete, so a test sees what really leaves the disk.
func realEpisodes(t *testing.T, sql ...string) (*world, []int64, *Cleanup, string) {
	t.Helper()
	w, _, ids, c, _ := episodeWorld(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	for e := 1; e <= 4; e++ {
		if err := os.WriteFile(filepath.Join(dir, "s", "S1E"+strconv.Itoa(e)+".mkv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	execAll(t, w, append([]string{"UPDATE library_folders SET path = '" + filepath.ToSlash(dir) + "'"}, sql...)...)
	execAll(t, w, "UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	c.RemoveEpisodes = (&library.Service{Store: w.s}).RemoveEpisodes
	return w, ids, c, dir
}

func execAll(t *testing.T, w *world, qs ...string) {
	t.Helper()
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range qs {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func onDisk(t *testing.T, dir string) int {
	t.Helper()
	got, _ := filepath.Glob(filepath.Join(dir, "s", "*.mkv"))
	return len(got)
}

// runDays runs the rules on day 0, 4 and 8 and returns what each run did.
func runDays(t *testing.T, c *Cleanup) []CleanupRunResult {
	t.Helper()
	var out []CleanupRunResult
	for _, d := range []int{0, 4, 8} {
		at := time.Now().AddDate(0, 0, d)
		c.Now = func() time.Time { return at }
		res, err := c.Run(context.Background(), domain.System)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, res)
	}
	return out
}

// Keep the newest 2 of 4 moves the two old files to Recently deleted, keeps
// the newest two and does nothing more on later runs.
func TestCleanupEpisodeFilesLeave(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	if runs[0].Marked != 2 || runs[1].RemovedEpisodes != 2 || runs[2].Marked != 0 || onDisk(t, dir) != 2 {
		t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
	}
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
	if keep != 0 {
		t.Fatal("a deleted episode is still kept up to date")
	}
}

// An episode whose file HolyArrs would keep is left alone with a reason,
// not marked, half deleted and marked again after every wait.
func TestCleanupEpisodeKeptFilesSkipped(t *testing.T) {
	for name, sql := range map[string]string{
		"found on disk": "UPDATE files SET origin = 'found'",
		"look-only":     "UPDATE library_folders SET look_only = 1",
	} {
		t.Run(name, func(t *testing.T) {
			w, ids, c, dir := realEpisodes(t, sql)
			saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
			runs := runDays(t, c)
			if runs[0].Marked != 0 || runs[1].RemovedEpisodes != 0 || runs[2].Marked != 0 || onDisk(t, dir) != 4 {
				t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
			}
			var keep int
			_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
			out, _ := c.Preview(context.Background(), CleanupRule{Name: "p", Kind: "show", AppliesTo: "episodes", Conditions: CleanupConditions{KeepNewest: intp(2)}})
			if keep != 1 || len(out.Matches) != 0 || len(out.Skipped) != 2 || out.Skipped[0].Skip != "file_kept" {
				t.Fatalf("keep %d, preview %+v", keep, out)
			}
		})
	}
}

// Hands-off mode keeps files on disk, so an episode rule picks nothing.
func TestCleanupEpisodeHandsOffSkips(t *testing.T) {
	w, _, c, dir := realEpisodes(t)
	if err := parts.SetHandsOff(context.Background(), w.s, nil, true, domain.System); err != nil {
		t.Fatal(err)
	}
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(1)}})
	runs := runDays(t, c)
	out, _ := c.Preview(context.Background(), CleanupRule{Name: "p", Kind: "show", AppliesTo: "episodes", Conditions: CleanupConditions{KeepNewest: intp(1)}})
	if runs[0].Marked != 0 || onDisk(t, dir) != 4 || len(out.Skipped) != 3 || out.Skipped[0].Skip != "hands_off" {
		t.Fatalf("runs %+v, preview %+v", runs, out)
	}
}

// One file holds S01E02 and S01E03 and Keep the newest 2 keeps E03: E02
// stays with its file, E01 goes.
func TestCleanupEpisodeSharedFileStays(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	execAll(t, w, "UPDATE slots SET file_id = (SELECT file_id FROM slots WHERE item_id = "+strconv.FormatInt(ids[1], 10)+") WHERE item_id = "+strconv.FormatInt(ids[2], 10),
		"UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	if runs[0].Marked != 1 || runs[1].RemovedEpisodes != 1 || runs[2].Marked != 0 || onDisk(t, dir) != 3 {
		t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
	}
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[1]).Scan(&keep)
	if keep != 1 {
		t.Fatal("the episode sharing a kept file lost keep up to date")
	}
}

// A show whose due episodes are past the run's size limit goes in parts,
// and does not hold back the shows after it.
func TestCleanupEpisodeBigShowInParts(t *testing.T) {
	w, _, ids, c, calls := episodeWorld(t)
	execAll(t, w, "UPDATE files SET size = 214748364800") // 200 GiB each
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(1)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.RemovedEpisodes != 2 || len(*calls) != 2 || !(*calls)[1].apply || len((*calls)[1].ids) != 2 || (*calls)[1].ids[0] != ids[0] {
		t.Fatalf("first run %+v %v, calls %+v", res, err, *calls)
	}
	if res, _ = c.Run(context.Background(), domain.System); res.RemovedEpisodes != 1 {
		t.Fatalf("second run %+v", res)
	}
}

// Pausing an episode rule from a screen that does not send applies_to
// keeps it an episode rule.
func TestCleanupEpisodeRuleEditKeepsScope(t *testing.T) {
	w, _, _, c, _ := episodeWorld(t)
	r := saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 7, Conditions: CleanupConditions{KeepNewest: intp(5)}})
	rec := cleanupMux(w, c)(nil, "PUT", "/api/v1/library/cleanup-rules/"+strconv.FormatInt(r.ID, 10),
		`{"name":"rule","kind":"show","library_folder_id":null,"conditions":{"keep_newest":5},"grace_days":7,"never_add":false,"plex_label":false,"state":"off"}`)
	got, _ := getCleanupRule(context.Background(), w.s.Read(), r.ID)
	if rec.Code != 200 || got.AppliesTo != "episodes" || got.Conditions.KeepNewest == nil || got.State != "off" {
		t.Fatalf("%d %s: %+v", rec.Code, rec.Body, got)
	}
}

// A rule for one Library folder leaves alone an episode that also has a copy
// in another folder: deleting it would take that copy too.
func TestCleanupEpisodeOtherFolderSkipped(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	var lf int64
	_ = w.s.Read().QueryRow("SELECT id FROM library_folders LIMIT 1").Scan(&lf)
	other := filepath.ToSlash(t.TempDir())
	copyEpisode(t, w, ids[0], lf, other)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", LibraryFolderID: &lf, GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	if runs[0].Marked != 1 || runs[1].RemovedEpisodes != 1 || runs[2].Marked != 0 || onDisk(t, dir) != 3 {
		t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
	}
}

// One file holds E01 and E02, and E01 also has a copy in another folder. A
// rule for one folder leaves both; with a rule for every folder after it,
// both go together instead of waiting on Leaving soon for good.
func TestCleanupEpisodeSharedFileOtherFolder(t *testing.T) {
	for _, every := range []bool{false, true} {
		t.Run("every folder too "+strconv.FormatBool(every), func(t *testing.T) {
			w, ids, c, dir := realEpisodes(t)
			var lf int64
			_ = w.s.Read().QueryRow("SELECT id FROM library_folders LIMIT 1").Scan(&lf)
			execAll(t, w, "UPDATE slots SET file_id = (SELECT file_id FROM slots WHERE item_id = "+strconv.FormatInt(ids[0], 10)+") WHERE item_id = "+strconv.FormatInt(ids[1], 10))
			other := t.TempDir()
			if err := os.MkdirAll(filepath.Join(other, "s"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(other, "s", "S1E1.mkv"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			copyEpisode(t, w, ids[0], lf, filepath.ToSlash(other))
			r := CleanupRule{Kind: "show", AppliesTo: "episodes", LibraryFolderID: &lf, GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}}
			saveRule(t, w, r)
			gone := 0
			if every {
				r.LibraryFolderID, gone = nil, 2
				saveRule(t, w, r)
			}
			runs := runDays(t, c)
			if runs[0].Marked != gone || runs[1].RemovedEpisodes != gone || onDisk(t, dir) != 4-gone/2 || onDisk(t, other) != 1-gone/2 {
				t.Fatalf("runs %+v, %d and %d files left", runs, onDisk(t, dir), onDisk(t, other))
			}
		})
	}
}

// copyEpisode gives an episode a copy in a second Library folder, other: each
// row copied with a new id.
func copyEpisode(t *testing.T, w *world, item, lf int64, other string) {
	t.Helper()
	cp := func(table, where, set string) []string {
		return []string{"DROP TABLE IF EXISTS temp.cp", "CREATE TEMP TABLE cp AS SELECT * FROM " + table + " WHERE " + where,
			"UPDATE temp.cp SET id = NULL, " + set, "INSERT INTO " + table + " SELECT * FROM temp.cp"}
	}
	slot := "(SELECT file_id FROM slots WHERE item_id = " + strconv.FormatInt(item, 10) + ")"
	var qs []string
	qs = append(qs, cp("library_folders", "id = "+strconv.FormatInt(lf, 10), "path = '"+other+"'")...)
	qs = append(qs, cp("versions", "id = (SELECT version_id FROM files WHERE id = "+slot+")", "library_folder_id = (SELECT max(id) FROM library_folders), is_main = 0, label = '4K'")...)
	qs = append(qs, cp("files", "id = "+slot, "version_id = (SELECT max(id) FROM versions)")...)
	qs = append(qs, cp("slots", "item_id = "+strconv.FormatInt(item, 10), "version_id = (SELECT max(id) FROM versions), file_id = (SELECT max(id) FROM files)")...)
	execAll(t, w, append(qs, "UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")...)
}

// A file that also holds a special stays, so its episode is left alone.
func TestCleanupEpisodeFileWithSpecialSkipped(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	var show int64
	_ = w.s.Read().QueryRow("SELECT title_id FROM items WHERE id = ?", ids[0]).Scan(&show)
	id0 := strconv.FormatInt(ids[0], 10)
	execAll(t, w,
		"INSERT INTO items(title_id, kind, numbers, keep_up_to_date, source_ids, created_at, updated_at, created_by, updated_by) SELECT title_id, 'episode', '{\"season\":0,\"episode\":1}', 1, '{}', created_at, updated_at, created_by, updated_by FROM items WHERE id = "+id0,
		"INSERT INTO slots(item_id, version_id, state, file_id, created_at, updated_at, created_by, updated_by) SELECT (SELECT max(id) FROM items), version_id, state, file_id, created_at, updated_at, created_by, updated_by FROM slots WHERE item_id = "+id0,
		"UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
	if runs[0].Marked != 1 || runs[1].RemovedEpisodes != 1 || runs[2].Marked != 0 || onDisk(t, dir) != 3 || keep != 1 {
		t.Fatalf("runs %+v, %d files left, keep %d", runs, onDisk(t, dir), keep)
	}
}

// Two episodes in one file, marked on different days: the first waits for
// the second, then both go together with their file.
func TestCleanupEpisodeFileMatesGoTogether(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	execAll(t, w, "UPDATE slots SET file_id = (SELECT file_id FROM slots WHERE item_id = "+strconv.FormatInt(ids[0], 10)+") WHERE item_id = "+strconv.FormatInt(ids[1], 10),
		"UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	_ = os.Remove(filepath.Join(dir, "s", "S1E2.mkv"))
	rule := saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	at := time.Now()
	c.Now = func() time.Time { return at }
	// Day 0: only E1 is marked (as if E2 had been picked later).
	execAll(t, w, "INSERT INTO cleanup_episode_marks(item_id, title_id, rule_id, marked_at, leaves_at) SELECT id, title_id, "+strconv.FormatInt(rule.ID, 10)+", '"+at.UTC().AddDate(0, 0, -3).Format(time.RFC3339)+"', '"+at.UTC().Format(time.RFC3339)+"' FROM items WHERE id = "+strconv.FormatInt(ids[0], 10))
	res, _ := c.Run(context.Background(), domain.System) // E2 gets marked now, E1 is due but waits
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
	if res.RemovedEpisodes != 0 || keep != 1 || onDisk(t, dir) != 3 {
		t.Fatalf("E1 went alone: %+v keep %d disk %d", res, keep, onDisk(t, dir))
	}
	at = at.AddDate(0, 0, 4)
	if res, _ = c.Run(context.Background(), domain.System); res.RemovedEpisodes != 2 || onDisk(t, dir) != 2 {
		t.Fatalf("together: %+v disk %d", res, onDisk(t, dir))
	}
}

// Hands-off turned on during the wait: the plan keeps the files, so nothing
// is deleted and the episodes stay kept up to date.
func TestCleanupEpisodeHandsOffDuringWait(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	at := time.Now()
	c.Now = func() time.Time { return at }
	if res, _ := c.Run(context.Background(), domain.System); res.Marked != 2 {
		t.Fatalf("not marked: %+v", res)
	}
	snapOld := c.RemoveEpisodes
	c.RemoveEpisodes = func(ctx context.Context, title int64, sc library.RemoveScope, ch library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error) {
		ch.DeleteFiles = false // what hands-off does inside the Library's delete
		return snapOld(ctx, title, sc, ch, apply, by)
	}
	at = at.AddDate(0, 0, 4)
	res, _ := c.Run(context.Background(), domain.System)
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
	if res.RemovedEpisodes != 0 || keep != 1 || onDisk(t, dir) != 4 {
		t.Fatalf("%+v keep %d disk %d", res, keep, onDisk(t, dir))
	}
}

// Two episodes in one file bigger than a run's limit still go, together.
func TestCleanupEpisodeOversizeFileGoesWhole(t *testing.T) {
	w, _, ids, c, calls := episodeWorld(t)
	execAll(t, w, "UPDATE slots SET file_id = (SELECT file_id FROM slots WHERE item_id = "+strconv.FormatInt(ids[0], 10)+") WHERE item_id = "+strconv.FormatInt(ids[1], 10),
		"UPDATE files SET size = 322122547200") // 300 GiB, counted for each episode in it
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.RemovedEpisodes != 2 || len(*calls) != 2 || len((*calls)[1].ids) != 2 {
		t.Fatalf("%+v %v, calls %+v", res, err, *calls)
	}
}
