package downloads

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func openMatchTestStore(t *testing.T) *database.Store {
	t.Helper()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestUnsureCategoriesQueryPlan(t *testing.T) {
	t.Parallel()
	s := openMatchTestStore(t)

	rows, err := s.Read().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+unsureCategoriesSQL)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, fmt.Sprintf("%d|%d|%d|%s", id, parent, notused, detail))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	plan := strings.Join(lines, "\n")
	t.Log(plan)

	if !strings.Contains(plan, "USING INDEX dl_items_downloader_lower_key") {
		t.Fatalf("missing dl_items_downloader_lower_key in query plan:\n%s", plan)
	}
	if !strings.Contains(plan, "USING INDEX dl_match_queue_downloader_lower_key") {
		t.Fatalf("missing dl_match_queue_downloader_lower_key in query plan:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN i") || strings.Contains(plan, "SCAN q") {
		t.Fatalf("unexpected table scan in query plan:\n%s", plan)
	}
}

func TestUnsureCategoriesLookup(t *testing.T) {
	t.Parallel()
	s := openMatchTestStore(t)
	ctx := context.Background()

	err := s.Write(ctx, func(tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO client_links (downloader_id, hash, state, matched_at) VALUES (1, 'abc1', 'unsure', 't')`,
			`INSERT INTO client_links (downloader_id, hash, state, matched_at) VALUES (1, 'def2', 'unsure', 't')`,
			`INSERT INTO client_links (downloader_id, hash, state, matched_at) VALUES (1, 'ghi3', 'unsure', 't')`,
			`INSERT INTO client_links (downloader_id, hash, state, matched_at) VALUES (1, 'jkl4', 'linked', 't')`,
			`INSERT INTO dl_items (downloader_id, key, category) VALUES (1, 'ABC1', 'movies')`,
			`INSERT INTO dl_items (downloader_id, key, category) VALUES (1, 'JKL4', 'movies')`,
			`INSERT INTO dl_match_queue (downloader_id, key, category) VALUES (1, 'DEF2', 'tv')`,
		}
		for _, q := range stmts {
			if _, txErr := tx.Exec(q); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := unsureCategories(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d categories (%v), want 2", len(got), got)
	}
	if got[itemKey{id: 1, key: "abc1"}] != "movies" {
		t.Fatalf("abc1 category = %q, want movies", got[itemKey{id: 1, key: "abc1"}])
	}
	if got[itemKey{id: 1, key: "def2"}] != "tv" {
		t.Fatalf("def2 category = %q, want tv", got[itemKey{id: 1, key: "def2"}])
	}
}
