package requests

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/alerts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// fakeShows answers one show by any of its ids.
type fakeShows struct{ shows map[string]metadata.Show }

func (f *fakeShows) SearchShows(context.Context, string) ([]metadata.Show, error) { return nil, nil }

func (f *fakeShows) Show(_ context.Context, id string) (metadata.Show, error) {
	if sh, ok := f.shows[id]; ok {
		return sh, nil
	}
	return metadata.Show{}, metadata.ErrShowNotFound
}

func at(s string) *time.Time { t, _ := time.Parse(time.RFC3339, s); return &t }

// askShow is a show with specials, an aired first season and a second
// season with one aired episode and one far ahead.
func askShow() metadata.Show {
	return metadata.Show{Source: "tmdb", Name: "Lab Show", Year: 2025, Status: "running",
		IDs:     map[string]string{"tmdb": "100", "tvdb": "200", "imdb": "tt0100"},
		Seasons: []metadata.Season{{Number: 0, Name: "Specials"}, {Number: 1, Name: "Season 1"}, {Number: 2, Name: "Season 2"}},
		Episodes: []metadata.Episode{
			{Season: 0, Number: 1, Name: "Extra", AirDate: at("2025-03-01T12:00:00Z"), AirDay: "2025-03-01"},
			{Season: 1, Number: 1, Name: "Pilot", AirDate: at("2025-01-06T02:00:00Z"), AirDay: "2025-01-05"},
			{Season: 1, Number: 2, Name: "Second", AirDate: at("2025-01-13T02:00:00Z"), AirDay: "2025-01-12"},
			{Season: 2, Number: 1, Name: "Return", AirDate: at("2026-01-05T02:00:00Z"), AirDay: "2026-01-04"},
			{Season: 2, Number: 2, Name: "Far", AirDate: at("2099-01-05T02:00:00Z"), AirDay: "2099-01-04"},
		}}
}

// showRig is the asks rig with a show Library folder and the fake source.
func showRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	sh := askShow()
	r.svc.Library.Shows = metadata.ShowSources{"tmdb": &fakeShows{shows: map[string]metadata.Show{"tmdb:100": sh, "tvdb:200": sh, "imdb:tt0100": sh}}}
	if _, err := library.AddFolder(context.Background(), r.st, library.FolderInput{Path: t.TempDir(), Kind: "show", Label: "Shows"}, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	return r
}

type seasonRow struct {
	keep bool
	n    int
}

func seasonKeeps(t *testing.T, st *database.Store, titleID int64) map[int]bool {
	t.Helper()
	rows, err := st.Read().Query("SELECT number, keep_up_to_date FROM parts WHERE title_id = ? AND kind = 'season'", titleID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var s seasonRow
		if err := rows.Scan(&s.n, &s.keep); err != nil {
			t.Fatal(err)
		}
		out[s.n] = s.keep
	}
	return out
}

func TestShowAskSeasonsJoinApproveAndAskAgain(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()

	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Ask
	if a.Kind != "show" || a.State != domain.AskAsked || a.Name != "Lab Show" || len(a.Seasons) != 1 || a.Seasons[0] != 1 || a.Ref != "tmdb:100" {
		t.Fatalf("ask %+v", a)
	}
	if e := hasEvent(r.events(t), domain.EventAskMade); e == nil || e.Summary != "ana asked for Lab Show (2025), season 1" {
		t.Fatalf("event %+v", e)
	}
	// An unknown season is refused.
	if _, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{7}); !errors.Is(err, ErrNoSuchSeason) {
		t.Fatalf("season 7: %v", err)
	}
	// bo asks for the same season by the TVDB id: he joins ana's ask.
	res, err = r.svc.AskShow(ctx, r.bo, "tvdb:200", []int{1})
	if err != nil || !res.Joined || res.Ask.ID != a.ID {
		t.Fatalf("join %+v %v", res, err)
	}
	// bo also wants season 2 while the ask waits: the ask grows, no new one.
	res, err = r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2})
	if err != nil || res.Ask.ID != a.ID || len(res.Ask.Seasons) != 2 || !res.Already {
		t.Fatalf("wider %+v %v", res, err)
	}
	var n int
	_ = r.st.Read().QueryRow("SELECT count(*) FROM asks").Scan(&n)
	if n != 1 {
		t.Fatalf("%d asks, want 1", n)
	}

	got, err := r.svc.Approve(ctx, a.ID, r.luis, ApproveOptions{Note: "enjoy"})
	if err != nil {
		t.Fatal(err)
	}
	if got.State != domain.AskApproved || got.TitleID == nil {
		t.Fatalf("approved %+v", got)
	}
	keeps := seasonKeeps(t, r.st, *got.TitleID)
	if keeps[0] || !keeps[1] || !keeps[2] {
		t.Fatalf("season switches after approval %v", keeps)
	}
	var why string
	_ = r.st.Read().QueryRow("SELECT why_added FROM titles WHERE id = ?", *got.TitleID).Scan(&why)
	if why != "ask" {
		t.Fatalf("why added %q", why)
	}
	e := hasEvent(r.events(t), domain.EventAskApproved)
	if e == nil || e.Data["approved_by"] != "luis" || !strings.Contains(e.Summary, "seasons 1 and 2") {
		t.Fatalf("approved event %+v", e)
	}
	if asked, _ := e.Data["asked_by"].([]any); len(asked) != 2 {
		t.Fatalf("asked_by %v", e.Data["asked_by"])
	}
	if ids := askerIDs(e.Data["asked_by_ids"]); len(ids) != 2 {
		t.Fatalf("asked_by_ids %v", e.Data["asked_by_ids"])
	}
	var msgs int
	_ = r.st.Read().QueryRow("SELECT count(*) FROM messages WHERE kind = 'approved'").Scan(&msgs)
	if msgs != 2 {
		t.Fatalf("%d approved messages, want 2", msgs)
	}

	// The whole show is now kept: asking for it says it is in the Library.
	var in *InLibraryError
	if _, err := r.svc.AskShow(ctx, r.ana, "imdb:tt0100", nil); !errors.As(err, &in) || !in.Show || in.TitleID != *got.TitleID {
		t.Fatalf("in library: %v", err)
	}
	// Season 1 asked again while the approved ask is open joins it.
	res, err = r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil || res.Ask.ID != a.ID {
		t.Fatalf("join approved %+v %v", res, err)
	}
}

func TestShowAskForSeasonsNotKeptYet(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	// luis adds the show with only the latest season kept.
	tid, _, err := shows.New(r.svc.Library).AddShow(ctx, "tmdb:100", shows.ShowAddOptions{Seasons: "latest"}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	// A whole-show ask becomes an ask for the seasons not kept yet.
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ask.Seasons) != 1 || res.Ask.Seasons[0] != 1 {
		t.Fatalf("seasons asked %v", res.Ask.Seasons)
	}
	if _, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	if k := seasonKeeps(t, r.st, tid); !k[1] || !k[2] || k[0] {
		t.Fatalf("season switches %v", k)
	}
}

// A show added from disk follows only new episodes, so its older seasons
// are not kept up to date. A season with a file on disk for every aired
// episode is held all the same, whatever Keep up to date says (the show's
// own switch, a look-only folder): a whole-show ask, as a Plex watchlist
// makes, asks only for the rest, and so does a second person's. A single
// episode with a file is held too. An episode with no air date is not out
// yet. Only files present in the ask's own copy count.
func TestShowAskLeavesOutWhatIsOnDisk(t *testing.T) {
	ctx := context.Background()
	exec := func(t *testing.T, r *rig, q string, args ...any) int64 {
		t.Helper()
		var changed int64
		err := r.st.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.Exec(q, args...)
			if err == nil {
				changed, err = res.RowsAffected()
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	const episode = `SELECT i.id FROM items i JOIN parts p ON p.id = i.part_id WHERE p.title_id = ? AND p.number = ? AND json_extract(i.numbers, '$.episode') = ?`
	// putFile puts a file on disk for an episode in the Version vid (0: the
	// show's only one).
	putFile := func(t *testing.T, r *rig, tid, vid int64, e [2]int) {
		t.Helper()
		err := r.st.Write(ctx, func(tx *sql.Tx) error {
			q, args := "SELECT id, version_id FROM slots WHERE item_id = ("+episode+")", []any{tid, e[0], e[1]}
			dir := "Lab Show/"
			if vid != 0 {
				q, args, dir = q+" AND version_id = ?", append(args, vid), "Lab Show 4K/"
			}
			var slot, ver int64
			if err := tx.QueryRow(q, args...).Scan(&slot, &ver); err != nil {
				return err
			}
			f := &mediafiles.File{SlotIDs: []int64{slot}, VersionID: ver, RelativePath: dir + strconv.Itoa(e[0]) + "x" + strconv.Itoa(e[1]) + ".mkv",
				Size: 1 << 30, AddedAt: time.Now().UTC(), Languages: []string{}, MediaInfo: map[string]any{}, Origin: "found", PlacedBy: "none", Role: "main", State: "present"}
			if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
				return err
			}
			_, err := tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", f.ID, slot)
			return err
		})
		if err != nil {
			t.Fatalf("S%02dE%02d in: %v", e[0], e[1], err)
		}
	}
	onDisk := func(t *testing.T, eps ...[2]int) (*rig, int64) {
		t.Helper()
		r := showRig(t)
		tid, _, err := shows.New(r.svc.Library).AddShow(ctx, "tmdb:100", shows.ShowAddOptions{Seasons: library.SeasonsFuture}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, r, "UPDATE parts SET keep_up_to_date = 0 WHERE title_id = ?", tid)
		for _, e := range eps {
			putFile(t, r, tid, 0, e)
		}
		return r, tid
	}
	undated := func(t *testing.T, r *rig, tid int64, season, ep int) {
		t.Helper()
		if n := exec(t, r, "UPDATE items SET air_date = NULL, air_day = NULL WHERE id = ("+episode+")", tid, season, ep); n != 1 {
			t.Fatalf("S%02dE%02d undated: %d rows", season, ep, n)
		}
	}
	asks := func(t *testing.T, r *rig, p Person, want ...int) Result {
		t.Helper()
		res, err := r.svc.AskShow(ctx, p, "tmdb:100", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Ask.Seasons, want) {
			t.Fatalf("seasons asked %v, want %v", res.Ask.Seasons, want)
		}
		return res
	}
	inLibrary := func(t *testing.T, r *rig, seasons []int, eps []domain.AskEpisodes) {
		t.Helper()
		var in *InLibraryError
		if res, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", seasons, eps); !errors.As(err, &in) || !in.Ready {
			t.Fatalf("%v %v: want in the Library and ready, got %v (asked %v %v)", seasons, eps, err, res.Ask.Seasons, res.Ask.Episodes)
		}
	}
	// Ticking Look only turns the show's own switch off.
	lookOnly := func(t *testing.T, r *rig, tid int64) {
		t.Helper()
		var folder int64
		if err := r.st.Read().QueryRowContext(ctx, "SELECT library_folder_id FROM versions WHERE title_id = ?", tid).Scan(&folder); err != nil {
			t.Fatal(err)
		}
		on := true
		if _, err := library.UpdateFolder(ctx, r.st, folder, library.FolderChange{LookOnly: &on}, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	notStarted := func(t *testing.T, r *rig, tid int64, season int) {
		t.Helper()
		day := r.clock.AddDate(0, 0, 30)
		exec(t, r, "UPDATE items SET air_date = ?, air_day = ? WHERE part_id = (SELECT id FROM parts WHERE title_id = ? AND number = ?)",
			database.FormatTime(day), day.Format("2006-01-02"), tid, season)
	}
	s1e2 := []domain.AskEpisodes{{Season: 1, Episodes: []int{2}}}

	t.Run("a finished season in", func(t *testing.T) {
		r, _ := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		inLibrary(t, r, nil, s1e2)
		inLibrary(t, r, []int{1}, nil)
		asks(t, r, r.ana, 2)
	})
	t.Run("one of two aired episodes in", func(t *testing.T) {
		r, _ := onDisk(t, [2]int{1, 1})
		asks(t, r, r.ana, 1, 2)
	})
	t.Run("every aired episode in", func(t *testing.T) {
		// Season 2's second episode airs later.
		r, _ := onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		inLibrary(t, r, nil, nil)
	})
	t.Run("a file gone from disk", func(t *testing.T) {
		r, _ := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		exec(t, r, "UPDATE files SET state = 'missing' WHERE relative_path = 'Lab Show/1x2.mkv'")
		asks(t, r, r.ana, 1, 2)
	})
	t.Run("a file being replaced", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		exec(t, r, "UPDATE slots SET state = 'searching' WHERE item_id = ("+episode+")", tid, 1, 2)
		asks(t, r, r.ana, 2)
	})
	t.Run("a second person asks too", func(t *testing.T) {
		r, _ := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		first := asks(t, r, r.ana, 2)
		// Season 1 picked while that ask waits is refused, and the ask
		// stays as it is.
		var in *InLibraryError
		if _, err := r.svc.AskShowParts(ctx, r.bo, "tmdb:100", []int{1}, nil); !errors.As(err, &in) || !in.Ready {
			t.Fatalf("bo picks season 1: %v", err)
		}
		if a, _ := get(ctx, r.st.Read(), first.Ask.ID); !slices.Equal(a.Seasons, []int{2}) {
			t.Fatalf("after bo picks season 1 the ask asks for %v, want [2]", a.Seasons)
		}
		asks(t, r, r.bo, 2)
		if a, _ := get(ctx, r.st.Read(), first.Ask.ID); !slices.Equal(a.Seasons, []int{2}) {
			t.Fatalf("the joined ask asks for %v, want [2]", a.Seasons)
		}
		// Joining adds nothing, so it costs nothing from the weekly limit.
		var counted int
		if err := r.st.Read().QueryRowContext(ctx, "SELECT counted FROM ask_people WHERE ask_id = ? AND user_id = ?", first.Ask.ID, r.bo.UserID).Scan(&counted); err != nil || counted != 0 {
			t.Fatalf("bo's join counted %d %v, want 0", counted, err)
		}
		// A waiting ask for one episode of season 2 grows to season 2, not
		// to the whole show.
		r, _ = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		ep, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", nil, []domain.AskEpisodes{{Season: 2, Episodes: []int{1}}})
		if err != nil {
			t.Fatal(err)
		}
		asks(t, r, r.bo, 2)
		if a, _ := get(ctx, r.st.Read(), ep.Ask.ID); !slices.Equal(a.Seasons, []int{2}) {
			t.Fatalf("the widened ask asks for %v, want [2]", a.Seasons)
		}
	})
	t.Run("an approved ask for what is left", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		first := asks(t, r, r.ana, 2)
		if _, err := r.svc.Approve(ctx, first.Ask.ID, r.luis, ApproveOptions{}); err != nil {
			t.Fatal(err)
		}
		exec(t, r, "UPDATE titles SET keep_up_to_date = 0 WHERE id = ?", tid)
		res, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil)
		if err != nil || res.Ask.ID != first.Ask.ID {
			t.Fatalf("whole show beside the approved season 2 ask: %+v %v", res.Ask, err)
		}
	})
	t.Run("a waiting ask for future seasons", func(t *testing.T) {
		// It becomes the whole show only when the Library lacks something
		// asked for.
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		exec(t, r, "UPDATE titles SET keep_up_to_date = 0 WHERE id = ?", tid)
		fut, err := r.svc.AskShowFutureOnly(ctx, r.ana, "tmdb:100")
		if err != nil {
			t.Fatal(err)
		}
		if res, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil); err != nil || res.Ask.ID != fut.Ask.ID {
			t.Fatalf("whole show beside future seasons with season 2 missing: %+v %v", res.Ask, err)
		}
		if a, _ := get(ctx, r.st.Read(), fut.Ask.ID); a.FutureOnly || len(a.Seasons) != 0 {
			t.Fatalf("the future-seasons ask became %+v %v, want the whole show", a.Seasons, a.FutureOnly)
		}
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		exec(t, r, "UPDATE titles SET keep_up_to_date = 0 WHERE id = ?", tid)
		fut, err = r.svc.AskShowFutureOnly(ctx, r.ana, "tmdb:100")
		if err != nil {
			t.Fatal(err)
		}
		var in *InLibraryError
		if _, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil); !errors.As(err, &in) || !in.Ready {
			t.Fatalf("whole show beside future seasons with every aired episode in: %v", err)
		}
		if a, _ := get(ctx, r.st.Read(), fut.Ask.ID); !a.FutureOnly {
			t.Fatalf("the future-seasons ask became %+v, want it unchanged", a.Seasons)
		}
	})
	t.Run("a dropped episode", func(t *testing.T) {
		// The source no longer lists S01E02, which has no file.
		r, tid := onDisk(t, [2]int{1, 1})
		if n := exec(t, r, "UPDATE items SET dropped_at = ? WHERE id = ("+episode+")", database.FormatTime(r.clock), tid, 1, 2); n != 1 {
			t.Fatalf("dropped: %d rows", n)
		}
		asks(t, r, r.ana, 2)
	})
	t.Run("an episode out early", func(t *testing.T) {
		// S02E02 airs later, but its file is already on disk.
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		putFile(t, r, tid, 0, [2]int{2, 2})
		inLibrary(t, r, nil, []domain.AskEpisodes{{Season: 2, Episodes: []int{2}}})
	})
	t.Run("episodes with no air date", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1})
		undated(t, r, tid, 1, 2)
		asks(t, r, r.ana, 2)
		r, tid = onDisk(t, [2]int{1, 1})
		undated(t, r, tid, 1, 2)
		if res, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", nil, s1e2); err != nil || len(res.Ask.Episodes) != 1 {
			t.Fatalf("undated S01E02 with no file: %+v %v", res.Ask.Episodes, err)
		}
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		undated(t, r, tid, 1, 1)
		undated(t, r, tid, 1, 2)
		inLibrary(t, r, nil, s1e2)
		inLibrary(t, r, []int{1}, nil)
		// With one of the two undated files, season 1 is still asked for.
		r, tid = onDisk(t, [2]int{1, 1})
		undated(t, r, tid, 1, 1)
		undated(t, r, tid, 1, 2)
		if res, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", []int{1}, nil); err != nil || !slices.Equal(res.Ask.Seasons, []int{1}) {
			t.Fatalf("season 1 with one of two undated files: %+v %v", res.Ask.Seasons, err)
		}
	})
	t.Run("someone who gets both copies", func(t *testing.T) {
		// Their request brings the other copy too, so a season is left out
		// only when both copies hold it: not with no 4K copy yet, nor with
		// one that lacks season 1.
		r, _ := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		giveBoth(t, r, r.ana.UserID)
		asks(t, r, r.ana, 1, 2)
		fourKOf := func(t *testing.T, seasons []int, eps ...[2]int) (*rig, int64) {
			t.Helper()
			r, tid := onDisk(t, eps...)
			uhd, err := r.svc.AskShowFourK(ctx, r.bo, "tmdb:100", seasons, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{}); err != nil {
				t.Fatal(err)
			}
			exec(t, r, "UPDATE parts SET keep_up_to_date = 0 WHERE title_id = ?", tid)
			giveBoth(t, r, r.ana.UserID)
			return r, tid
		}
		r, _ = fourKOf(t, []int{2}, [2]int{1, 1}, [2]int{1, 2})
		if res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1}); err != nil || !slices.Equal(res.Ask.Seasons, []int{1}) {
			t.Fatalf("season 1 with a 4K copy that lacks it: %+v %v", res.Ask.Seasons, err)
		}
		r, _ = fourKOf(t, []int{2}, [2]int{1, 1}, [2]int{1, 2})
		if res, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", nil, s1e2); err != nil || len(res.Ask.Episodes) != 1 {
			t.Fatalf("S01E02 with a 4K copy that lacks it: %+v %v", res.Ask.Episodes, err)
		}
		// Both copies hold every aired episode.
		all := [][2]int{{1, 1}, {1, 2}, {2, 1}}
		r, tid := fourKOf(t, []int{1, 2}, all...)
		uhd, err := askCopy(ctx, r.st.Read(), tid, "show", QualityFourK, false)
		if err != nil || uhd == 0 {
			t.Fatalf("4K copy %d %v", uhd, err)
		}
		for _, e := range all {
			putFile(t, r, tid, uhd, e)
		}
		inLibrary(t, r, nil, nil)
		// A 4K request brings the plain copy too: season 1 only in the 4K
		// copy is still asked for (bo's open 4K ask is for season 2, so
		// there is nothing to join).
		r, tid = fourKOf(t, []int{2})
		if uhd, err = askCopy(ctx, r.st.Read(), tid, "show", QualityFourK, false); err != nil || uhd == 0 {
			t.Fatalf("4K copy %d %v", uhd, err)
		}
		putFile(t, r, tid, uhd, [2]int{1, 1})
		putFile(t, r, tid, uhd, [2]int{1, 2})
		if res, err := r.svc.AskShowFourK(ctx, r.ana, "tmdb:100", []int{1}, nil, false); err != nil || !slices.Equal(res.Ask.Seasons, []int{1}) {
			t.Fatalf("4K season 1 with only the 4K copy holding it: %+v %v", res.Ask.Seasons, err)
		}
		// An anime show gets no 4K copy when the anime 4K rule is off, so
		// the plain copy alone counts.
		animeNoFourK := func(t *testing.T, r *rig) {
			t.Helper()
			r.svc.AnimeMap = (&mapCounter{known: map[string]bool{"tmdb_tv:100": true}}).read
			set, err := ReadSettings(ctx, r.st.Read())
			if err != nil {
				t.Fatal(err)
			}
			set.ShowAnimeFourK = FourKOff
			if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
				t.Fatal(err)
			}
		}
		r, _ = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		giveBoth(t, r, r.ana.UserID)
		animeNoFourK(t, r)
		asks(t, r, r.ana, 2)
		// Every season kept up to date and no 4K copy yet: their request is
		// for the 4K copy, as before. An anime show gets none, so it is in
		// the Library, and asking ends.
		kept := func(t *testing.T) *rig {
			t.Helper()
			r, tid := onDisk(t)
			exec(t, r, "UPDATE parts SET keep_up_to_date = 1 WHERE title_id = ?", tid)
			giveBoth(t, r, r.ana.UserID)
			return r
		}
		r = kept(t)
		if res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", nil); err != nil || !res.Ask.FourK {
			t.Fatalf("kept show with no 4K copy: %+v %v", res.Ask, err)
		}
		r = kept(t)
		animeNoFourK(t, r)
		soon, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var in *InLibraryError
		_, err = r.svc.AskShow(soon, r.ana, "tmdb:100", nil)
		if soon.Err() != nil || !errors.As(err, &in) {
			t.Fatalf("kept anime show: %v", err)
		}
	})
	t.Run("the show's own switch off", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		exec(t, r, "UPDATE titles SET keep_up_to_date = 0 WHERE id = ?", tid)
		inLibrary(t, r, nil, s1e2)
		asks(t, r, r.ana, 2)
	})
	t.Run("a look-only folder", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		lookOnly(t, r, tid)
		inLibrary(t, r, nil, nil)
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		lookOnly(t, r, tid)
		asks(t, r, r.ana, 2)
	})
	t.Run("a season not started", func(t *testing.T) {
		// Nothing of season 2 has aired. Approving brings it when it airs,
		// so it is asked for, also with a file of it out early.
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		notStarted(t, r, tid, 2)
		asks(t, r, r.ana, 2)
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		notStarted(t, r, tid, 2)
		asks(t, r, r.ana, 2)
		// In a look-only folder nothing is fetched: the whole show is held,
		// with or without an early file, while seasons picked by hand still
		// ask for season 2.
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1})
		notStarted(t, r, tid, 2)
		lookOnly(t, r, tid)
		inLibrary(t, r, nil, nil)
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		notStarted(t, r, tid, 2)
		lookOnly(t, r, tid)
		inLibrary(t, r, nil, nil)
		if res, err := r.svc.AskShowParts(ctx, r.ana, "tmdb:100", []int{1, 2}, nil); err != nil || !slices.Equal(res.Ask.Seasons, []int{2}) {
			t.Fatalf("seasons 1 and 2 picked: %+v %v", res.Ask.Seasons, err)
		}
		// The same with season 1's episodes undated: it is ready to watch.
		r, tid = onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		undated(t, r, tid, 1, 1)
		undated(t, r, tid, 1, 2)
		notStarted(t, r, tid, 2)
		lookOnly(t, r, tid)
		inLibrary(t, r, nil, nil)
		// With no season wholly on disk, season 2 is asked for beside
		// season 1.
		r, tid = onDisk(t, [2]int{1, 1})
		notStarted(t, r, tid, 2)
		lookOnly(t, r, tid)
		asks(t, r, r.ana, 1, 2)
	})
	t.Run("nothing on disk", func(t *testing.T) {
		// Nothing has aired.
		r, tid := onDisk(t)
		notStarted(t, r, tid, 1)
		notStarted(t, r, tid, 2)
		lookOnly(t, r, tid)
		asks(t, r, r.ana, 1, 2)
		// No episode has an air date.
		r, tid = onDisk(t)
		exec(t, r, "UPDATE items SET air_date = NULL, air_day = NULL WHERE title_id = ?", tid)
		lookOnly(t, r, tid)
		asks(t, r, r.ana, 1, 2)
		// Season 1 is kept up to date with no files; season 2 has not
		// started and is not kept.
		r, tid = onDisk(t)
		exec(t, r, "UPDATE parts SET keep_up_to_date = 1 WHERE title_id = ? AND number = 1", tid)
		notStarted(t, r, tid, 2)
		asks(t, r, r.ana, 2)
	})
	t.Run("files only in the other copy", func(t *testing.T) {
		// Season 1 is in the plain copy; a 4K copy has none of it.
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		uhd, err := r.svc.AskShowFourK(ctx, r.bo, "tmdb:100", []int{2}, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{}); err != nil {
			t.Fatal(err)
		}
		exec(t, r, "UPDATE parts SET keep_up_to_date = 0 WHERE title_id = ?", tid)
		res, err := r.svc.AskShowFourK(ctx, r.ana, "tmdb:100", []int{1}, nil, false)
		if err != nil || !slices.Equal(res.Ask.Seasons, []int{1}) {
			t.Fatalf("4K season 1 with files only in the plain copy: %v", err)
		}
	})
	t.Run("an episode's file only in the other copy", func(t *testing.T) {
		r, tid := onDisk(t, [2]int{1, 1}, [2]int{1, 2})
		uhd, err := r.svc.AskShowFourK(ctx, r.bo, "tmdb:100", []int{2}, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{}); err != nil {
			t.Fatal(err)
		}
		exec(t, r, "UPDATE parts SET keep_up_to_date = 0 WHERE title_id = ?", tid)
		res, err := r.svc.AskShowFourK(ctx, r.ana, "tmdb:100", nil, s1e2, false)
		if err != nil || len(res.Ask.Episodes) != 1 || !slices.Equal(res.Ask.Episodes[0].Episodes, []int{2}) {
			t.Fatalf("4K episode 2 of season 1 with its file only in the plain copy: %+v %v", res.Ask.Episodes, err)
		}
	})
	t.Run("an approved season with no air dates is not ready on one file", func(t *testing.T) {
		r, tid := onDisk(t)
		undated(t, r, tid, 1, 1)
		undated(t, r, tid, 1, 2)
		res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{}); err != nil {
			t.Fatal(err)
		}
		exec(t, r, "UPDATE slots SET state = 'in_library' WHERE item_id = ("+episode+")", tid, 1, 1)
		if n, err := r.svc.CheckReady(ctx); err != nil || n != 0 {
			t.Fatalf("ready with one of two undated episodes in: %d %v", n, err)
		}
	})
}

func TestShowAskReadyWhenEveryAiredEpisodeIsIn(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	setSeason := func(season int, state string) {
		err := r.st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE slots SET state = ? WHERE item_id IN (SELECT i.id FROM items i JOIN parts p ON p.id = i.part_id
				WHERE p.title_id = ? AND p.number = ?)`, state, *a.TitleID, season)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// One of two aired episodes in: not ready yet.
	err = r.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE slots SET state = 'in_library' WHERE item_id = (SELECT i.id FROM items i JOIN parts p ON p.id = i.part_id
			WHERE p.title_id = ? AND p.number = 1 ORDER BY i.id LIMIT 1)`, *a.TitleID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.svc.CheckReady(ctx); err != nil || n != 0 {
		t.Fatalf("ready with half a season: %d %v", n, err)
	}
	setSeason(1, "in_library")
	if n, err := r.svc.CheckReady(ctx); err != nil || n != 1 {
		t.Fatalf("ready: %d %v", n, err)
	}
	r.svc.Wait()
	if m := r.fake.last(); m.Moment != alerts.MomentReady || !strings.Contains(m.Text, "Lab Show (2025), season 1") || len(m.People) != 1 || m.People[0].Name != "ana" {
		t.Fatalf("ready alert %+v", m)
	}
	if e := hasEvent(r.events(t), domain.EventAskAvailable); e == nil || !strings.Contains(e.Summary, "ready for ana") {
		t.Fatalf("ready event %+v", e)
	}
	got, _ := get(ctx, r.st.Read(), a.ID)
	if got.State != domain.AskAvailable {
		t.Fatalf("state %s", got.State)
	}
}

func TestShowAsksCountAgainstTheShowLimit(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	// bo has used his one show ask this week: a new show ask is refused,
	// and the message names the show limit.
	set, _ := ReadSettings(ctx, r.st.Read())
	set.ShowsPerWeek = 1
	if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	useAsk(t, r, r.bo.UserID, "show")
	var le *LimitError
	if _, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2}); !errors.As(err, &le) || le.Kind != KindShows ||
		!strings.Contains(err.Error(), "1 show in the last 7 days, which is your show limit") {
		t.Fatalf("show over the show limit: %v", err)
	}
	// His movie limit is untouched.
	if _, err := r.svc.Ask(ctx, r.bo, "900003"); err != nil {
		t.Fatalf("movie at the show limit: %v", err)
	}
	// A whole show is one ask, whatever its seasons; her own show limit
	// wins over the default.
	two := 2
	if err := SetPersonLimit(ctx, r.st, r.ana.UserID, PersonLimit{Shows: &two}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", nil); err != nil {
		t.Fatal(err)
	}
	l, _ := r.svc.LimitOf(ctx, r.ana)
	if l.Shows.PerWeek != 2 || l.Shows.Used != 1 || l.Shows.Left != 1 || l.Movies.Used != 0 || l.Movies.Left != DefaultPerWeek || l.Music.PerWeek != DefaultPerWeek {
		t.Fatalf("limits %+v", l)
	}
	// Joining her waiting ask is free for bo, even at his limit.
	if res, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2}); err != nil || !res.Joined {
		t.Fatalf("join at the limit: %+v %v", res, err)
	}
	// 0 is no limit for shows.
	set.ShowsPerWeek = 0
	if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	if l, _ := r.svc.LimitOf(ctx, r.bo); !l.Shows.NoLimit || l.Shows.Used != 1 {
		t.Fatalf("bo limits %+v", l)
	}
}

// useAsk writes one open ask of a kind for a person, as if they had asked
// just now (for a limit already used up).
func useAsk(t *testing.T, r *rig, userID int64, kind string) {
	t.Helper()
	ctx := context.Background()
	err := r.st.Write(ctx, func(tx *sql.Tx) error {
		a := domain.Ask{Kind: kind, TMDBID: "used-" + kind, Ref: "tmdb:used-" + kind, SourceIDs: map[string]string{"tmdb": "used-" + kind}, Seasons: []int{},
			Name: "Used", State: domain.AskAsked, AskedBy: userID, AskedAt: r.clock}
		if kind == "artist" {
			a.SourceIDs = map[string]string{"musicbrainz": "used-artist"}
			a.TMDBID = ""
		}
		if _, err := database.Insert(tx, "asks", &a, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO ask_people (ask_id, user_id, asked_at, counted) VALUES (?, ?, ?, 1)", a.ID, userID, database.FormatTime(r.clock))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAutoApproveAddsTheWholeShow(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.luis, "tmdb:100", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Ask.State != domain.AskApproved || !res.Ask.AutoApproved || res.Ask.TitleID == nil {
		t.Fatalf("auto %+v", res.Ask)
	}
	if k := seasonKeeps(t, r.st, *res.Ask.TitleID); k[0] || !k[1] || !k[2] {
		t.Fatalf("whole show seasons %v", k)
	}
}

func TestShowNeverAddAndTurnDown(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.TurnDown(ctx, res.Ask.ID, r.luis, "not this one"); err != nil {
		t.Fatal(err)
	}
	if e := hasEvent(r.events(t), domain.EventAskTurnedDown); e == nil || e.Data["turned_down_by"] != "luis" {
		t.Fatalf("turned down event %+v", e)
	}
	err = r.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, name, source_ids)
			VALUES ('2026-10-01T00:00:00.000000000Z', '{"kind":"system"}', '2026-10-01T00:00:00.000000000Z', '{"kind":"system"}', 'show', 'Lab Show', '{"tvdb":"200"}')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil); !errors.Is(err, shows.ErrShowNeverAdd) {
		t.Fatalf("never add: %v", err)
	}
}

func TestSeasonWords(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{{nil, "the whole show"}, {[]int{2}, "season 2"}, {[]int{1, 2}, "seasons 1 and 2"}, {[]int{1, 2, 4}, "seasons 1, 2 and 4"}} {
		if got := seasonWords(c.in); got != c.want {
			t.Errorf("%v: %q, want %q", c.in, got, c.want)
		}
	}
	if !covers(nil, []int{3}) || covers([]int{1}, nil) || !covers([]int{1, 2}, []int{2}) || covers([]int{1}, []int{1, 2}) {
		t.Error("covers")
	}
	if w := widen([]int{2}, []int{1}); len(w) != 2 || w[0] != 1 {
		t.Errorf("widen %v", w)
	}
}

// An approved ask that does not cover the seasons asked for never blocks a
// new ask: another member's other season, or the whole show, is asked anew.
func TestShowAskBesideAnApprovedPartialAsk(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	two, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2})
	if err != nil {
		t.Fatalf("season 2 beside an approved season 1: %v", err)
	}
	if two.Ask.ID == res.Ask.ID || two.Joined || len(two.Ask.Seasons) != 1 || two.Ask.Seasons[0] != 2 {
		t.Fatalf("new ask %+v", two)
	}
	// The whole show while only approved and waiting partial asks exist
	// joins the waiting one that now covers what is not kept.
	whole, err := r.svc.AskShow(ctx, r.ana, "tvdb:200", nil)
	if err != nil || whole.Ask.ID != two.Ask.ID {
		t.Fatalf("whole show %+v %v", whole, err)
	}
}

func TestWholeShowAskBesideAnApprovedPartialAsk(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	whole, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil)
	if err != nil {
		t.Fatalf("whole show beside an approved season 1: %v", err)
	}
	if whole.Ask.ID == res.Ask.ID || len(whole.Ask.Seasons) != 1 || whole.Ask.Seasons[0] != 2 {
		t.Fatalf("new ask %+v", whole)
	}
}

// Joining a waiting show ask with more seasons is a new ask for the
// joiner: it is counted against their show limit, and at the limit the ask
// is not widened.
func TestWideningAShowAskCountsAgainstTheLimit(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	one := 1
	if err := SetPersonLimit(ctx, r.st, r.bo.UserID, PersonLimit{Shows: &one}); err != nil {
		t.Fatal(err)
	}
	if err := SetPersonLimit(ctx, r.st, r.ana.UserID, PersonLimit{Shows: &one}); err != nil {
		t.Fatal(err)
	}
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	// A movie does not use bo's show limit; another show does.
	if _, err := r.svc.Ask(ctx, r.bo, "900002"); err != nil {
		t.Fatal(err)
	}
	useAsk(t, r, r.bo.UserID, "show")
	var le *LimitError
	if _, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2}); !errors.As(err, &le) {
		t.Fatalf("widening at the limit: %v", err)
	}
	got, _ := get(ctx, r.st.Read(), res.Ask.ID)
	if len(got.Seasons) != 1 {
		t.Fatalf("widened past the limit: %v", got.Seasons)
	}
	// A third member with room widens it and is counted.
	cy := Person{UserID: r.luis.UserID, Name: "luis"}
	w, err := r.svc.AskShow(ctx, cy, "tmdb:100", []int{2})
	if err != nil || !w.Joined || len(w.Ask.Seasons) != 2 {
		t.Fatalf("widen %+v %v", w, err)
	}
	var counted int
	_ = r.st.Read().QueryRow("SELECT counted FROM ask_people WHERE ask_id = ? AND user_id = ?", res.Ask.ID, cy.UserID).Scan(&counted)
	if counted != 1 {
		t.Fatalf("widening joiner counted %d, want 1", counted)
	}
}

// Asks of several kinds sent at once: each kind keeps its own limit, and a
// full movie limit never holds back a show.
func TestParallelAsksKeepEachKindLimit(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	if err := SaveSettings(ctx, r.st, Settings{MoviesPerWeek: 1, ShowsPerWeek: 1, MusicPerWeek: 1}, domain.System); err != nil {
		t.Fatal(err)
	}
	movies := []string{"693134", "900002", "900003", "900005"}
	errs := make([]error, len(movies)+1)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, id := range movies {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, errs[i] = r.svc.Ask(ctx, r.ana, id) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); <-start; _, errs[len(movies)] = r.svc.AskShow(ctx, r.ana, "tmdb:100", nil) }()
	close(start)
	wg.Wait()
	if errs[len(movies)] != nil {
		t.Fatalf("the show was held back: %v", errs[len(movies)])
	}
	ok := 0
	for _, err := range errs[:len(movies)] {
		var le *LimitError
		switch {
		case err == nil:
			ok++
		case !errors.As(err, &le) || le.Kind != KindMovies:
			t.Fatalf("unexpected %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d movie asks got through a limit of 1: %v", ok, errs)
	}
	if l, _ := r.svc.LimitOf(ctx, r.ana); l.Movies.Used != 1 || l.Shows.Used != 1 || l.Music.Used != 0 {
		t.Fatalf("limits %+v", l)
	}
}

// TestShowAskFutureSeasonsOnly: a Future seasons only ask is stored as
// such, a whole-show ask does not join it, and approving adds the show
// with only what is still to air wanted.
func TestShowAskFutureSeasonsOnly(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShowFutureOnly(ctx, r.ana, "tmdb:100")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ask.FutureOnly || len(res.Ask.Seasons) != 0 {
		t.Fatalf("ask %+v", res.Ask)
	}
	// bo asks for the future too: he joins.
	if j, err := r.svc.AskShowFutureOnly(ctx, r.bo, "tvdb:200"); err != nil || j.Ask.ID != res.Ask.ID {
		t.Fatalf("join %+v %v", j, err)
	}
	got, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if k := seasonKeeps(t, r.st, *got.TitleID); k[1] || !k[2] {
		t.Fatalf("season switches %v", k)
	}
	var choice string
	var past, ahead bool
	_ = r.st.Read().QueryRow("SELECT season_choice FROM titles WHERE id = ?", *got.TitleID).Scan(&choice)
	_ = r.st.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE title_id = ? AND name = 'Return'", *got.TitleID).Scan(&past)
	_ = r.st.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE title_id = ? AND name = 'Far'", *got.TitleID).Scan(&ahead)
	if choice != "future" || past || !ahead {
		t.Fatalf("choice %q past %v ahead %v", choice, past, ahead)
	}
	// Asking for the future again joins the open approved ask.
	if j, err := r.svc.AskShowFutureOnly(ctx, r.ana, "tmdb:100"); err != nil || j.Ask.ID != res.Ask.ID {
		t.Fatalf("again: %+v %v", j, err)
	}
}

// TestShowAskFutureOnlyForShowInLibrary: a show in the Library that keeps
// nothing is switched to Future seasons only on approval.
func TestShowAskFutureOnlyForShowInLibrary(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	tid, _, err := shows.New(r.svc.Library).AddShow(ctx, "tmdb:100", shows.ShowAddOptions{Seasons: "none", NewSeasons: "none"}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	// A whole-show ask waits; a future ask must not join it as the whole
	// show, and a whole-show ask must not join a future one.
	res, err := r.svc.AskShowFutureOnly(ctx, r.ana, "tmdb:100")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	if k := seasonKeeps(t, r.st, tid); k[1] || !k[2] {
		t.Fatalf("season switches %v", k)
	}
	var policy string
	_ = r.st.Read().QueryRow("SELECT new_parts_policy FROM titles WHERE id = ?", tid).Scan(&policy)
	if policy != "all" {
		t.Fatalf("policy %q", policy)
	}
	whole, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", nil)
	if err != nil || whole.Ask.ID == res.Ask.ID || whole.Ask.FutureOnly {
		t.Fatalf("whole %+v %v", whole, err)
	}
}

// an approved show ask is looked for at once (scan, then a search of
// what the title wants), not at the next missing search hours away; with
// Search on approve off it waits for that search as before.
func TestApprovedShowAskSearchesAtOnce(t *testing.T) {
	queued := func(r *rig, tid int64) int {
		var n int
		_ = r.st.Read().QueryRow("SELECT count(*) FROM jobs WHERE dedupe_key = ?", "scan_then_search:"+strconv.FormatInt(tid, 10)).Scan(&n)
		return n
	}
	r := showRig(t)
	ctx := context.Background()
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	if n := queued(r, *got.TitleID); n != 1 {
		t.Fatalf("scan then search queued %d times, want 1", n)
	}

	off := showRig(t)
	set, _ := ReadSettings(ctx, off.st.Read())
	set.SearchOnApprove = false
	if err := SaveSettings(ctx, off.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	res, _ = off.svc.AskShow(ctx, off.ana, "tmdb:100", []int{1})
	got, err = off.svc.Approve(ctx, res.Ask.ID, off.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve off %+v %v", got, err)
	}
	if n := queued(off, *got.TitleID); n != 0 {
		t.Fatalf("Search on approve off still queued %d", n)
	}
}

// A show the anime ID lists know goes to the anime show folder, whatever
// its genres say. Each anime folder must be a folder of its own kind.
func TestAnimeShowAskGoesToTheAnimeFolder(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	movies, anime := animeFolder(t, r, "movie"), animeFolder(t, r, "show")
	r.svc.AnimeMap = (&mapCounter{known: map[string]bool{"tmdb_tv:100": true}}).read
	res, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if f := copies(t, r, *got.TitleID)[0].folder; f != anime {
		t.Fatalf("mapped show in folder %d, want the anime folder %d", f, anime)
	}
	set, err := ReadSettings(ctx, r.st.Read())
	if err != nil || set.AnimeLibraryFolderID != movies || set.ShowAnimeLibraryFolderID != anime {
		t.Fatalf("read back %+v %v", set, err)
	}
	bad := set
	bad.AnimeLibraryFolderID = anime
	if err := SaveSettings(ctx, r.st, bad, domain.System); !errors.Is(err, library.ErrNotMovieFolder) {
		t.Fatalf("a show folder for anime movies: %v", err)
	}
	bad = set
	bad.ShowAnimeLibraryFolderID = movies
	if err := SaveSettings(ctx, r.st, bad, domain.System); !errors.Is(err, library.ErrNotShowFolder) {
		t.Fatalf("a movie folder for anime shows: %v", err)
	}
}
