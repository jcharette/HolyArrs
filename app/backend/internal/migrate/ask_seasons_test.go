package migrate

import (
	"context"
	"database/sql"
	"maps"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func seerrAsk(id, by int64, done bool, ids map[string]string, seasons ...int) Request {
	at := time.Date(2026, 9, int(id), 10, 0, 0, 0, time.UTC).Format(time.RFC3339)
	return Request{SourceID: id, Kind: "show", IDs: ids, State: "approved", Done: done, Seasons: seasons, By: by, Created: at, Updated: at}
}

func askSeasons(t *testing.T, l *moveLab) map[string]string {
	t.Helper()
	rows, err := l.st.Read().Query("SELECT a.seasons, a.state || ' ' || (SELECT count(*) FROM ask_people p WHERE p.ask_id = a.id) FROM asks a WHERE a.kind = 'show'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var seasons, state string
		if err := rows.Scan(&seasons, &state); err != nil {
			t.Fatal(err)
		}
		if _, twice := out[seasons]; twice {
			t.Errorf("two requests for seasons %s", seasons)
		}
		out[seasons] = state
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Requests for other seasons of one show stay apart, so none is lost; the
// same season asked for twice is one request with two people.
func TestMoveShowRequestsKeepTheirSeasons(t *testing.T) {
	ids := map[string]string{"tmdb": "1399"}
	l := newMoveLabWith(t, func(_, _, seerr *Snapshot) {
		seerr.Users = append(seerr.Users, User{SourceID: 3, Name: "Bo", Permissions: []string{"REQUEST"}})
		seerr.Requests = []Request{
			seerrAsk(14, 2, false, ids, 3, 4),
			seerrAsk(13, 3, false, ids, 4),
			seerrAsk(12, 3, false, ids, 5),
			seerrAsk(11, 3, true, ids, 3),
		}
	})
	l.move(t, Choices{})
	got := askSeasons(t, l)
	want := map[string]string{"[3,4]": "approved 2", "[5]": "approved 1", "[3]": "available 1"}
	if len(got) != len(want) {
		t.Errorf("requests %v, want %v", got, want)
	}
	for s, w := range want {
		if got[s] != w {
			t.Errorf("seasons %s: %q, want %q", s, got[s], w)
		}
	}
}

// Importing the same data again changes nothing, also when a request was
// finished in between; undoing both takes every request away.
func TestMoveShowRequestsTwice(t *testing.T) {
	ids := map[string]string{"tmdb": "1399"}
	l := newMoveLabWith(t, func(_, _, seerr *Snapshot) {
		seerr.Users = append(seerr.Users, User{SourceID: 3, Name: "Bo", Permissions: []string{"REQUEST"}})
		for i := range seerr.Users {
			seerr.Users[i].Kind, seerr.Users[i].ExternalID = "plex", strings.Repeat("7", i+3)
		}
		seerr.Requests = []Request{seerrAsk(14, 2, false, ids, 3, 4), seerrAsk(13, 3, false, ids, 4), seerrAsk(12, 2, false, ids, 5), seerrAsk(11, 3, true, ids, 1)}
	})
	first := l.move(t, Choices{})
	want := map[string]string{"[3,4]": "approved 2", "[5]": "approved 1", "[1]": "available 1"}
	if got := askSeasons(t, l); !maps.Equal(got, want) {
		t.Fatalf("first import %v, want %v", got, want)
	}
	finish := func(state string) {
		if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE asks SET state = ? WHERE seasons IN ('[3,4]', '[5]')", state)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	finish("available")
	second := l.move(t, Choices{})
	want = map[string]string{"[3,4]": "available 2", "[5]": "available 1", "[1]": "available 1"}
	if got := askSeasons(t, l); !maps.Equal(got, want) {
		t.Errorf("second import %v, want %v", got, want)
	}
	for _, key := range []string{"ask:seerr:14", "ask:seerr:13", "ask:seerr:12", "ask:seerr:11"} {
		if got := lineOf(t, second.Report, key); got.Result != ResAlready {
			t.Errorf("%s: %s %s", key, got.Result, got.Detail)
		}
	}
	finish("approved")
	l.undo(t, second.ID)
	l.undo(t, first.ID)
	if got := askSeasons(t, l); len(got) != 0 {
		t.Errorf("left after undo: %v", got)
	}
}

// A request of someone left out is kept under the owner; importing again
// finds it there too, finished or not.
func TestMoveShowRequestsOfSomeoneLeftOutTwice(t *testing.T) {
	ids := map[string]string{"tmdb": "1399"}
	l := newMoveLabWith(t, func(_, _, seerr *Snapshot) {
		seerr.Users = append(seerr.Users, User{SourceID: 3, Name: "Bo", Permissions: []string{"REQUEST"}})
		seerr.Requests = []Request{seerrAsk(12, 3, false, ids, 5), seerrAsk(11, 3, true, ids, 3)}
	})
	l.people["person:seerr:3"] = "skip"
	first := l.move(t, Choices{})
	want := map[string]string{"[5]": "approved 1", "[3]": "available 1"}
	if got := askSeasons(t, l); !maps.Equal(got, want) {
		t.Fatalf("first import %v, want %v", got, want)
	}
	second := l.move(t, Choices{})
	if got := askSeasons(t, l); !maps.Equal(got, want) {
		t.Errorf("second import %v, want %v", got, want)
	}
	for _, key := range []string{"ask:seerr:12", "ask:seerr:11"} {
		if got := lineOf(t, second.Report, key); got.Result != ResAlready {
			t.Errorf("%s: %s %s", key, got.Result, got.Detail)
		}
	}
	l.undo(t, second.ID)
	l.undo(t, first.ID)
	if got := askSeasons(t, l); len(got) != 0 {
		t.Errorf("left after undo: %v", got)
	}
}

// A request that comes back asking for more, edited in Seerr or from another
// Seerr with the same numbers, is not taken for the finished one.
func TestMoveShowRequestComesBackWithMoreSeasons(t *testing.T) {
	ids := map[string]string{"tmdb": "1399"}
	seerr := func(seasons ...int) *Snapshot {
		s := &Snapshot{Kind: Seerr, Via: ViaAPI, Users: []User{{SourceID: 1, Name: "luis", Admin: true, Owner: true},
			{SourceID: 2, Name: "Ana", Kind: "plex", ExternalID: "77", Permissions: []string{"REQUEST"}}},
			Requests: []Request{seerrAsk(12, 2, false, ids, seasons...)}}
		s.finish()
		return s
	}
	l := newMoveLabWith(t, nil)
	run := func(s *Snapshot) {
		saved, err := Save(context.Background(), l.st, 1, s)
		if err != nil {
			t.Fatal(err)
		}
		l.snaps = []int64{saved.ID}
		l.move(t, Choices{})
	}
	run(seerr(3))
	if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE asks SET state = 'available' WHERE seasons = '[3]'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	run(seerr(3, 4))
	run(seerr(5))
	want := map[string]string{"[3]": "available 1", "[3,4]": "approved 1", "[5]": "approved 1"}
	if got := askSeasons(t, l); !maps.Equal(got, want) {
		t.Errorf("requests %v, want %v", got, want)
	}
}

// An approved request whose seasons all came over with their files is
// finished at once; one that lacks an aired episode stays open. A season with
// nothing aired yet holds up only a request for it alone. The dry run says the
// same once the show is here.
func TestMoveShowRequestAlreadyIn(t *testing.T) {
	right := cunk(map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"})
	aired := time.Date(2022, 9, 1, 0, 0, 0, 0, time.UTC)
	right.Seasons = append(right.Seasons, metadata.Season{Number: 2})
	for _, e := range [][2]int{{1, 1}, {1, 2}, {2, 1}} {
		right.Episodes = append(right.Episodes, metadata.Episode{Season: e[0], Number: e[1], AirDate: &aired, AirDay: "2022-09-01"})
	}
	later := time.Date(2099, 9, 1, 0, 0, 0, 0, time.UTC)
	right.Seasons = append(right.Seasons, metadata.Season{Number: 3})
	right.Episodes = append(right.Episodes, metadata.Episode{Season: 3, Number: 1, AirDate: &later, AirDay: "2099-09-01"})
	l, _ := cunkSetup(t, cunkSonarr, []metadata.Show{right}, cunkFiles...)
	ids := map[string]string{"tvdb": "414217", "tmdb": "211"}
	seerr := &Snapshot{Kind: Seerr, Via: ViaAPI,
		Users:    []User{{SourceID: 1, Name: "luis", Admin: true, Owner: true}, {SourceID: 2, Name: "Ana", Permissions: []string{"REQUEST"}}},
		Requests: []Request{seerrAsk(21, 2, false, ids, 1), seerrAsk(22, 2, false, ids, 2), seerrAsk(23, 2, false, ids, 1, 3), seerrAsk(24, 2, false, ids, 3)}}
	seerr.finish()
	saved, err := Save(context.Background(), l.st, 1, seerr)
	if err != nil {
		t.Fatal(err)
	}
	l.snaps = append(l.snaps, saved.ID)
	l.people["person:seerr:2"] = "skip"
	l.move(t, Choices{})
	if n := l.count(t, showFilled); n != 2 {
		t.Fatalf("%d episodes have a file", n)
	}
	got := askSeasons(t, l)
	if got["[1]"] != "available 1" || got["[2]"] != "approved 1" || got["[1,3]"] != "available 1" || got["[3]"] != "approved 1" || len(got) != 4 {
		t.Errorf("requests %v", got)
	}
	if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM asks")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dry := l.mv.Run(context.Background(), 0, l.plan(t), true, domain.Actor{Kind: "user", ID: 1}, nil)
	for key, want := range map[string]string{"ask:seerr:21": "done", "ask:seerr:22": "approved", "ask:seerr:23": "done", "ask:seerr:24": "approved"} {
		if got := lineOf(t, dry, key); !strings.HasPrefix(got.Detail, want) {
			t.Errorf("dry run, %s: %s %q, want %q", key, got.Result, got.Detail, want)
		}
	}
}

// A movie request finished in the old app, or here since, is not added again
// by the next import.
func TestMoveMovieRequestsTwice(t *testing.T) {
	l := newMoveLabWith(t, func(_, _, seerr *Snapshot) {
		done, open := seerrAsk(11, 2, true, map[string]string{"tmdb": "9001"}), seerrAsk(12, 2, false, map[string]string{"tmdb": "9002"})
		for i := range seerr.Users {
			seerr.Users[i].Kind, seerr.Users[i].ExternalID = "plex", strings.Repeat("7", i+3)
		}
		done.Kind, open.Kind = "movie", "movie"
		seerr.Requests = []Request{done, open}
	})
	first := l.move(t, Choices{})
	if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE asks SET state = 'available' WHERE tmdb_id = '9002'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	second := l.move(t, Choices{})
	if n := l.count(t, "SELECT count(*) FROM asks WHERE kind = 'movie'"); n != 2 {
		t.Errorf("%d movie requests, want 2", n)
	}
	for _, key := range []string{"ask:seerr:11", "ask:seerr:12"} {
		if got := lineOf(t, second.Report, key); got.Result != ResAlready {
			t.Errorf("%s: %s %s", key, got.Result, got.Detail)
		}
	}
	l.undo(t, second.ID)
	l.undo(t, first.ID)
	if n := l.count(t, "SELECT count(*) FROM asks WHERE kind = 'movie'"); n != 0 {
		t.Errorf("%d left after undo", n)
	}
}
