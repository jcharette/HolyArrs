package migrate

import (
	"net/http"
	"path/filepath"
	"slices"
	"testing"
)

// A show that is partly there finishes a request only when the seasons asked
// for are there; a movie, and a show that is fully there, always do.
func TestSeerrPartlyAvailableShow(t *testing.T) {
	season := func(n, status int) any { return map[string]any{"seasonNumber": n, "status": status} }
	req := func(id, media int, fourK bool, seasons ...any) any {
		m := map[string]any{"mediaType": "tv", "tmdbId": 1000 + id, "status": media, "status4k": 1}
		if fourK {
			m["status"], m["status4k"] = 5, media
		}
		return map[string]any{"id": id, "status": 2, "is4k": fourK, "media": m, "seasons": seasons,
			"requestedBy": map[string]any{"id": 1}, "modifiedBy": map[string]any{"id": 1}}
	}
	reqs := []any{
		req(1, 4, false, season(3, 2)),
		req(2, 4, false, season(2, 5), season(1, 5)), // season 1 was added later
		req(3, 4, false, season(1, 5), season(2, 2)),
		req(4, 5, false, season(1, 2)),
		req(5, 4, false), // its seasons were deleted
		req(6, 4, true, season(1, 2)),
		req(7, 3, false, season(1, 2)),
	}
	want := map[int64]bool{1: false, 2: true, 3: false, 4: true, 5: true, 6: false, 7: false}
	page := func(all []any) func(*http.Request) any {
		return func(*http.Request) any {
			return map[string]any{"pageInfo": map[string]any{"pages": 1, "page": 1, "results": len(all)}, "results": all}
		}
	}
	srv := fakeAPI(t, "X-API-Key", "S3CR3T_PARTLY", map[string]any{
		"/api/v1/status":        map[string]any{"version": "3.5.0"},
		"/api/v1/user":          page([]any{map[string]any{"id": 1, "username": "ana", "userType": 2, "permissions": 32}}),
		"/api/v1/request":       page(reqs),
		"/api/v1/settings/main": map[string]any{},
	})
	s := read(t, api(Seerr, srv.URL, "S3CR3T_PARTLY"))
	if len(s.Requests) != len(want) {
		t.Fatalf("requests %+v", s.Requests)
	}
	for _, rq := range s.Requests {
		if rq.Done != want[rq.SourceID] || rq.State != "approved" {
			t.Errorf("request %d: done %v, state %s", rq.SourceID, rq.Done, rq.State)
		}
		if !slices.IsSorted(rq.Seasons) {
			t.Errorf("request %d: seasons %v", rq.SourceID, rq.Seasons)
		}
	}
}

func TestSeerrPartlyAvailableShowInBackup(t *testing.T) {
	db := append(seerrDB(true),
		`UPDATE media SET status = 4 WHERE id = 2`,
		`UPDATE media_request SET is4k = 0 WHERE id = 11`,
		`INSERT INTO media_request VALUES (14, 2, 'tv', 0, 2, 2, 1, '2026-10-02', '2026-10-03')`,
		`INSERT INTO season_request VALUES (3, 2, 5, 14)`)
	zp := filepath.Join(t.TempDir(), "config.zip")
	makeZip(t, zp, map[string][]byte{"config/db/db.sqlite3": dbBytes(t, db...), "config/settings.json": []byte("{}")})
	s := read(t, file(Seerr, zp))
	want := map[int64]bool{10: false, 11: false, 12: true, 14: true}
	for _, rq := range s.Requests {
		if rq.Done != want[rq.SourceID] {
			t.Errorf("request %d: done %v", rq.SourceID, rq.Done)
		}
	}
	if len(s.Requests) != len(want) {
		t.Errorf("requests %+v", s.Requests)
	}
}
