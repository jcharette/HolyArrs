package migrate

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The seasons of the show tell what a request is still waiting for: one never
// completed (Overseerr before 1.35, Jellyseerr before 2.6), and one completed
// before its season came (Seerr since 3.2).
var seasonsThereWant = map[int64]bool{
	21: true,  // partly there, its season is
	22: false, // partly there, its season is not
	23: false, // partly there, one of its two seasons is
	24: false, // fully there, but not the season asked for
	25: false, // fully there, its season is so new that it is not listed
	26: false, // 4K: only the plain copy of the season is there
	27: true,  // 4K: the 4K copy is there
	29: true,  // fully there, no season is listed
	28: false, // completed by the app, but its season is only on its way
	30: true,  // completed, and its season is there
	31: true,  // completed, its season was deleted since
	32: false, // completed at once on a fully there show, its season is not listed
	33: false, // approved: the season was deleted, then asked for again
	34: true,  // completed, the show lists no seasons
	35: true,  // no season left to wait for
	36: false, // completed, but its season is only partly there
}

func checkSeasonsThere(t *testing.T, s *Snapshot) {
	t.Helper()
	seen := 0
	for _, rq := range s.Requests {
		want, ok := seasonsThereWant[rq.SourceID]
		if !ok {
			continue
		}
		seen++
		if rq.Done != want || rq.State != "approved" {
			t.Errorf("request %d: done %v, want %v (%s)", rq.SourceID, rq.Done, want, rq.State)
		}
	}
	if seen != len(seasonsThereWant) {
		t.Errorf("%d of %d requests", seen, len(seasonsThereWant))
	}
}

func TestSeerrSeasonsThere(t *testing.T) {
	media := func(id, status, status4k int) map[string]any {
		return map[string]any{"id": id, "mediaType": "tv", "tmdbId": 100 + id, "status": status, "status4k": status4k}
	}
	req := func(id, status int, fourK bool, m map[string]any, seasons ...int) any {
		var ss []any
		for _, n := range seasons {
			ss = append(ss, map[string]any{"seasonNumber": n, "status": status})
		}
		return map[string]any{"id": id, "status": status, "is4k": fourK, "media": m, "seasons": ss,
			"requestedBy": map[string]any{"id": 1}, "modifiedBy": map[string]any{"id": 1}}
	}
	part, full := media(1, 4, 4), media(2, 5, 1)
	reqs := []any{req(21, 2, false, part, 1), req(22, 2, false, part, 2), req(23, 2, false, part, 1, 2), req(24, 2, false, full, 3),
		req(25, 2, false, full, 9), req(26, 2, true, part, 1), req(27, 2, true, part, 3), req(28, 5, false, part, 2), req(29, 2, false, media(3, 5, 1), 1),
		req(30, 5, false, part, 1), req(31, 5, false, part, 4), req(32, 5, false, full, 9), req(33, 2, false, part, 4), req(34, 5, false, media(3, 5, 1), 1), req(35, 2, false, part), req(36, 5, false, part, 5)}
	season := func(n, plain, fourK int) any {
		return map[string]any{"seasonNumber": n, "status": plain, "status4k": fourK}
	}
	part2, full2 := media(1, 4, 4), media(2, 5, 1)
	part2["seasons"] = []any{season(1, 5, 2), season(2, 3, 1), season(3, 1, 5), season(4, 7, 1), season(5, 4, 1)}
	full2["seasons"] = []any{season(1, 5, 1), season(3, 1, 1)}
	page := func(all ...any) func(*http.Request) any {
		return func(*http.Request) any {
			return map[string]any{"pageInfo": map[string]any{"pages": 1, "page": 1, "results": len(all)}, "results": all}
		}
	}
	srv := fakeAPI(t, "X-API-Key", "S3CR3T_THERE", map[string]any{
		"/api/v1/status":        map[string]any{"version": "1.34.0"},
		"/api/v1/user":          page(map[string]any{"id": 1, "username": "ana", "userType": 2, "permissions": 32}),
		"/api/v1/request":       page(reqs...),
		"/api/v1/media":         page(full2, part2, media(3, 5, 1)),
		"/api/v1/settings/main": map[string]any{},
	})
	checkSeasonsThere(t, read(t, api(Overseerr, srv.URL, "S3CR3T_THERE")))
}

func TestSeerrSeasonsThereInBackup(t *testing.T) {
	db := append(seerrDB(false),
		`ALTER TABLE media ADD COLUMN status4k INTEGER`,
		`INSERT INTO media VALUES (51, 'tv', 151, NULL, NULL, 4, 4), (52, 'tv', 152, NULL, NULL, 5, 1), (53, 'tv', 153, NULL, NULL, 5, 1)`,
		`CREATE TABLE season (id INTEGER PRIMARY KEY, seasonNumber INTEGER, status INTEGER, status4k INTEGER, mediaId INTEGER)`,
		`INSERT INTO season VALUES (1, 1, 5, 2, 51), (2, 2, 3, 1, 51), (3, 3, 1, 5, 51), (6, 4, 7, 1, 51), (4, 1, 5, 1, 52), (5, 3, 1, 1, 52), (7, 5, 4, 1, 51)`,
		`INSERT INTO media_request SELECT value, CASE WHEN value IN (28, 30, 31, 32, 34, 36) THEN 5 ELSE 2 END, 'tv', value IN (26, 27), CASE WHEN value IN (24, 25, 32) THEN 52 WHEN value IN (29, 34) THEN 53 ELSE 51 END, 2, 1, '2024-10-02', '2024-10-03'
			FROM json_each('[21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36]')`,
		`INSERT INTO season_request (seasonNumber, status, requestId) VALUES (1, 2, 21), (2, 2, 22), (1, 2, 23), (2, 2, 23), (3, 2, 24), (9, 2, 25), (1, 2, 26), (3, 2, 27), (2, 5, 28), (1, 2, 29), (1, 5, 30), (4, 5, 31), (9, 5, 32), (4, 2, 33), (1, 5, 34), (5, 5, 36)`)
	zp := filepath.Join(t.TempDir(), "config.zip")
	makeZip(t, zp, map[string][]byte{"config/db/db.sqlite3": dbBytes(t, db...), "config/settings.json": []byte("{}")})
	checkSeasonsThere(t, read(t, file(Overseerr, zp)))
}

// A stopped answer fails the read; an app that can't give this list does not,
// and the import says so.
func TestSeerrSeasonsListFails(t *testing.T) {
	one := func(m map[string]any) map[string]any {
		return map[string]any{"pageInfo": map[string]any{"pages": 1}, "results": []any{m}}
	}
	routes := map[string]any{
		"/api/v1/status": map[string]any{"version": "1.34.0"},
		"/api/v1/user":   one(map[string]any{"id": 1, "username": "ana", "permissions": 32}),
		"/api/v1/request": one(map[string]any{"id": 1, "status": 2, "requestedBy": map[string]any{"id": 1}, "seasons": []any{map[string]any{"seasonNumber": 1, "status": 2}},
			"media": map[string]any{"id": 1, "mediaType": "tv", "tmdbId": 5, "status": 5}}),
		"/api/v1/settings/main": map[string]any{},
	}
	srv := fakeAPI(t, "X-API-Key", "S3CR3T_LIST", routes)
	if s := read(t, api(Overseerr, srv.URL, "S3CR3T_LIST")); len(s.Requests) != 1 || !s.Requests[0].Done ||
		!slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "seasons of its shows") }) {
		t.Errorf("without the list: %+v %q", s.Requests, s.Notes)
	}
	routes["/api/v1/media"] = func(*http.Request) any { panic(http.ErrAbortHandler) }
	if _, err := Read(context.Background(), api(Overseerr, srv.URL, "S3CR3T_LIST")); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a cut-off list: %v", err)
	}
}
