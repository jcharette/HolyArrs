package requests

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

func giveBoth(t *testing.T, r *rig, userID int64) {
	t.Helper()
	if err := SetPersonQualities(context.Background(), r.st, userID, PersonQualities{MovieBoth: true, ShowBoth: true}); err != nil {
		t.Fatal(err)
	}
}

func versionCounts(t *testing.T, r *rig, titleID int64) (all, fourK int) {
	t.Helper()
	if err := r.st.Read().QueryRow(`SELECT count(*), count(*) FILTER (WHERE four_k) FROM versions WHERE title_id = ?`, titleID).Scan(&all, &fourK); err != nil {
		t.Fatal(err)
	}
	return all, fourK
}

// A person given both copies makes one plain request and gets two Versions,
// also without the ask_four_k permission.
func TestBothCopiesOnApproval(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	giveBoth(t, r, r.ana.UserID)
	ana := r.ana
	ana.NoFourK = true
	p, err := r.svc.Ask(ctx, ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	a, said, err := r.svc.ApproveSaying(ctx, p.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || said != "" || a.TitleID == nil || a.FourK {
		t.Fatalf("%+v %q %v", a, said, err)
	}
	if all, fourK := versionCounts(t, r, *a.TitleID); all != 2 || fourK != 1 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

func TestBothCopiesOnAutoApproveShow(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	giveBoth(t, r, r.ana.UserID)
	ana := r.ana
	ana.AutoApproveShows = true
	p, err := r.svc.AskShow(ctx, ana, "tmdb:100", []int{1})
	if err != nil || p.Ask.TitleID == nil {
		t.Fatalf("%+v %v", p, err)
	}
	if cs := copies(t, r, *p.Ask.TitleID); len(cs) != 2 || cs[0].fourK || !cs[1].fourK {
		t.Fatalf("copies %+v", cs)
	}
}

// A 4K request from such a person brings the plain copy too.
func TestBothCopiesFromFourKRequest(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	giveBoth(t, r, r.ana.UserID)
	p, err := r.svc.Ask4K(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.svc.Approve(ctx, p.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || a.TitleID == nil {
		t.Fatalf("%+v %v", a, err)
	}
	if all, fourK := versionCounts(t, r, *a.TitleID); all != 2 || fourK != 1 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

// Joining someone else's request, before or after it is approved, still
// brings the second copy.
func TestBothCopiesOnJoin(t *testing.T) {
	for _, after := range []bool{false, true} {
		r := newRig(t)
		ctx := context.Background()
		giveBoth(t, r, r.ana.UserID)
		first, err := r.svc.Ask(ctx, r.bo, "693134")
		if err != nil {
			t.Fatal(err)
		}
		if !after {
			if _, err := r.svc.Ask(ctx, r.ana, "693134"); err != nil {
				t.Fatal(err)
			}
		}
		a, err := r.svc.Approve(ctx, first.Ask.ID, r.luis, ApproveOptions{})
		if err != nil || a.TitleID == nil {
			t.Fatalf("%+v %v", a, err)
		}
		if after {
			if _, err := r.svc.Ask(ctx, r.ana, "693134"); err != nil {
				t.Fatal(err)
			}
		}
		if all, fourK := versionCounts(t, r, *a.TitleID); all != 2 || fourK != 1 {
			t.Fatalf("after approval %v: versions %d, 4K %d", after, all, fourK)
		}
	}
}

// A title added by hand with only its plain copy: their request is for the
// 4K one.
func TestBothCopiesFillsMissingFourK(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := library.AddMovie(ctx, r.st, movie("Dune: Part Two", 2024, "693134"), library.AddOptions{}, nil, r.clock, domain.System); err != nil {
		t.Fatal(err)
	}
	giveBoth(t, r, r.ana.UserID)
	ana := r.ana
	ana.AutoApprove = true
	p, err := r.svc.Ask(ctx, ana, "693134")
	if err != nil || !p.Ask.FourK || p.Ask.TitleID == nil {
		t.Fatalf("%+v %v", p, err)
	}
	if all, fourK := versionCounts(t, r, *p.Ask.TitleID); all != 2 || fourK != 1 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

// A movie the owner's Plex already holds: their request fetches only the 4K
// copy, never the plain one again.
func TestBothCopiesOwnedOnServerGetsOnlyFourK(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	ownOn(t, r, "Plex", [2]string{"movie", "tmdb:693134"})
	giveBoth(t, r, r.ana.UserID)
	p, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil || !p.Ask.FourK {
		t.Fatalf("%+v %v", p, err)
	}
	a, err := r.svc.Approve(ctx, p.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || a.TitleID == nil {
		t.Fatalf("%+v %v", a, err)
	}
	if all, fourK := versionCounts(t, r, *a.TitleID); all != 1 || fourK != 1 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

// Without the switch nothing changes: one request, one copy.
func TestBothCopiesOffKeepsOneCopy(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	p, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.svc.Approve(ctx, p.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || a.TitleID == nil {
		t.Fatalf("%+v %v", a, err)
	}
	if all, fourK := versionCounts(t, r, *a.TitleID); all != 1 || fourK != 0 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

// Anime gets no 4K copy when the anime 4K rule is Never, so someone who gets
// both copies is told the title is there instead of being switched to a 4K
// request that turns back into a plain one: a movie in the Library or on a
// server, asked for plain or 4K, and a show kept in full, asked for future
// seasons only, or on a server. A title that is not anime still gets its 4K
// request.
func TestBothCopiesAnimeWithNoFourK(t *testing.T) {
	ctx := context.Background()
	never := func(t *testing.T, r *rig) {
		t.Helper()
		set, err := ReadSettings(ctx, r.st.Read())
		if err != nil {
			t.Fatal(err)
		}
		set.AnimeFourK, set.ShowAnimeFourK = FourKOff, FourKOff
		if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
			t.Fatal(err)
		}
		giveBoth(t, r, r.ana.UserID)
	}
	// told asks with a deadline, so asking that never ends fails.
	told := func(t *testing.T, ask func(context.Context) (Result, error)) {
		t.Helper()
		soon, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var in *InLibraryError
		res, err := ask(soon)
		if soon.Err() != nil {
			t.Fatalf("still asking after 10 s: %v", err)
		}
		if !errors.As(err, &in) {
			t.Fatalf("want in the Library, got %+v %v", res.Ask, err)
		}
	}
	animeMovie := func(t *testing.T) (*rig, metadata.Movie) {
		t.Helper()
		r := newRig(t)
		m := movie("Paper Garden", 2024, "900011")
		m.Genres, m.OriginalLanguage = []string{"Animation"}, "ja"
		md := r.svc.Metadata.(*metadata.Static)
		md.Movies = append(md.Movies, m)
		never(t, r)
		return r, m
	}
	askMovie := func(r *rig) func(context.Context) (Result, error) {
		return func(c context.Context) (Result, error) { return r.svc.Ask(c, r.ana, "900011") }
	}
	animeShow := func(t *testing.T) *rig {
		t.Helper()
		r := showRig(t)
		r.svc.AnimeMap = (&mapCounter{known: map[string]bool{"tmdb_tv:100": true}}).read
		never(t, r)
		return r
	}
	keptShow := func(t *testing.T) *rig {
		t.Helper()
		r := animeShow(t)
		if _, _, err := shows.New(r.svc.Library).AddShow(ctx, "tmdb:100", shows.ShowAddOptions{Seasons: library.SeasonsAll}, domain.System); err != nil {
			t.Fatal(err)
		}
		return r
	}
	t.Run("a movie in the Library", func(t *testing.T) {
		r, m := animeMovie(t)
		if _, err := library.AddMovie(ctx, r.st, m, library.AddOptions{}, nil, r.clock, domain.System); err != nil {
			t.Fatal(err)
		}
		told(t, askMovie(r))
	})
	t.Run("a 4K request for a movie in the Library", func(t *testing.T) {
		r, m := animeMovie(t)
		if _, err := library.AddMovie(ctx, r.st, m, library.AddOptions{}, nil, r.clock, domain.System); err != nil {
			t.Fatal(err)
		}
		told(t, func(c context.Context) (Result, error) { return r.svc.Ask4K(c, r.ana, "900011") })
	})
	t.Run("a movie on a server", func(t *testing.T) {
		r, _ := animeMovie(t)
		ownOn(t, r, "Plex", [2]string{"movie", "tmdb:900011"})
		told(t, askMovie(r))
	})
	t.Run("a show kept in full", func(t *testing.T) {
		r := keptShow(t)
		told(t, func(c context.Context) (Result, error) { return r.svc.AskShow(c, r.ana, "tmdb:100", nil) })
	})
	t.Run("future seasons only", func(t *testing.T) {
		r := keptShow(t)
		told(t, func(c context.Context) (Result, error) { return r.svc.AskShowFutureOnly(c, r.ana, "tmdb:100") })
	})
	t.Run("a show on a server", func(t *testing.T) {
		r := animeShow(t)
		ownOn(t, r, "Jelly", [2]string{"show", "tvdb:200"})
		told(t, func(c context.Context) (Result, error) { return r.svc.AskShow(c, r.ana, "tmdb:100", nil) })
	})
	// The metadata server is busy on every other look and says anime on the
	// rest. The first answer counts, so the request ends after one look.
	firstLook := func(t *testing.T, r *rig, ask func(context.Context) (Result, error)) {
		t.Helper()
		looks := 0
		r.svc.AnimeMap = func(context.Context, string, string) (metadata.AnimeMap, error) {
			if looks++; looks%2 == 1 {
				return metadata.AnimeMap{}, metadata.ErrServiceBusy
			}
			return metadata.AnimeMap{Entries: []metadata.AnimeEntry{{}}}, nil
		}
		soon, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if res, err := ask(soon); err != nil || !res.Ask.FourK || looks != 1 {
			t.Fatalf("want a 4K request after one look, got %+v %v after %d", res.Ask, err, looks)
		}
	}
	t.Run("a movie whose anime check changes its answer", func(t *testing.T) {
		r := newRig(t)
		if _, err := library.AddMovie(ctx, r.st, movie("Dune: Part Two", 2024, "693134"), library.AddOptions{}, nil, r.clock, domain.System); err != nil {
			t.Fatal(err)
		}
		never(t, r)
		firstLook(t, r, func(c context.Context) (Result, error) { return r.svc.Ask(c, r.ana, "693134") })
	})
	t.Run("a show on a server whose anime check changes its answer", func(t *testing.T) {
		r := animeShow(t)
		ownOn(t, r, "Jelly", [2]string{"show", "tvdb:200"})
		firstLook(t, r, func(c context.Context) (Result, error) { return r.svc.AskShow(c, r.ana, "tmdb:100", nil) })
	})
	t.Run("a line kept as its own copy", func(t *testing.T) {
		r := newOwnCopyRig(t, false, true).rig
		dub, err := r.svc.AskQuality(ctx, r.bo, "900002", "own-dub")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Approve(ctx, dub.Ask.ID, r.luis, ApproveOptions{}); err != nil {
			t.Fatal(err)
		}
		pinExec(t, r, "UPDATE asks SET state = 'available'")
		r.svc.AnimeMap = (&mapCounter{known: map[string]bool{"tmdb_movie:900002": true}}).read
		never(t, r)
		told(t, func(c context.Context) (Result, error) { return r.svc.AskQuality(c, r.ana, "900002", "own-dub") })
	})
	t.Run("a title that is not anime", func(t *testing.T) {
		r := newRig(t)
		if _, err := library.AddMovie(ctx, r.st, movie("Dune: Part Two", 2024, "693134"), library.AddOptions{}, nil, r.clock, domain.System); err != nil {
			t.Fatal(err)
		}
		never(t, r)
		if res, err := r.svc.Ask(ctx, r.ana, "693134"); err != nil || !res.Ask.FourK {
			t.Fatalf("want a 4K request, got %+v %v", res.Ask, err)
		}
	})
}
