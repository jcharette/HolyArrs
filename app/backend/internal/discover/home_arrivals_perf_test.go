package discover

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func explainPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain %q: %v", query, err)
	}
	var out []string
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			_ = rows.Close()
			t.Fatalf("scan plan: %v", err)
		}
		out = append(out, detail)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close plan rows: %v", err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("plan rows err: %v", err)
	}
	return strings.Join(out, " / ")
}

func TestHomeArrivalsQueryPlans(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	db := s.Read()
	allWhere, allArgs := homeWhere([]string{"movie", "show", "artist"}, metadata.View{})
	kidWhere, kidArgs := homeWhere([]string{"show"}, metadata.View{Max: "TV-Y"})

	cutoffPlan := explainPlan(t, db, homeArrivalsCutoffSQL, homeArrivalsProbeFiles)
	if !strings.Contains(cutoffPlan, "COVERING INDEX files_added_at") {
		t.Errorf("cutoff query did not use covering files_added_at index: %s", cutoffPlan)
	}

	boundedPlan := explainPlan(t, db, homeArrivalsFilesSQL(allWhere, true), append([]any{"2026-01-01T00:00:00Z"}, allArgs...)...)
	for _, want := range []string{"COVERING INDEX files_added_at", "INDEX slots_file (file_id=?)", "USE TEMP B-TREE FOR LAST TERM OF ORDER BY"} {
		if !strings.Contains(boundedPlan, want) {
			t.Errorf("bounded files-first plan lacks %q: %s", want, boundedPlan)
		}
	}
	if strings.Contains(boundedPlan, "USE TEMP B-TREE FOR ORDER BY") {
		t.Errorf("bounded files-first plan did a full sort instead of using files_added_at: %s", boundedPlan)
	}

	unboundedPlan := explainPlan(t, db, homeArrivalsFilesSQL(allWhere, false), allArgs...)
	for _, want := range []string{"COVERING INDEX files_added_at", "INDEX slots_file (file_id=?)", "USE TEMP B-TREE FOR LAST TERM OF ORDER BY"} {
		if !strings.Contains(unboundedPlan, want) {
			t.Errorf("unbounded files-first plan lacks %q: %s", want, unboundedPlan)
		}
	}

	kidPlan := explainPlan(t, db, homeArrivalsTitlesSQL(kidWhere), kidArgs...)
	if !strings.Contains(kidPlan, "INDEX titles_kind") || strings.Contains(kidPlan, "files_added_at") {
		t.Errorf("titles-first fallback plan unexpected: %s", kidPlan)
	}

	statsWithKindPlan := explainPlan(t, db, `SELECT t.kind, t.id, f.size, f.media_info
		FROM files f JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE f.state = 'present' AND f.role = 'main' AND t.state != 'removed' AND t.kind IN (?,?,?)`,
		"movie", "show", "artist")
	if strings.Contains(statsWithKindPlan, "files_added_at") {
		t.Errorf("store_library_stats with kind unexpectedly used files_added_at: %s", statsWithKindPlan)
	}

	statsNoKindPlan := explainPlan(t, db, `SELECT t.kind, t.id, f.size, f.media_info
		FROM files f JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE f.state = 'present' AND f.role = 'main' AND t.state != 'removed'`)
	if strings.Contains(statsNoKindPlan, "files_added_at") {
		t.Errorf("store_library_stats without kind unexpectedly used files_added_at: %s", statsNoKindPlan)
	}
}

func seedArrivalsBenchDB(t *testing.T, s *database.Store, movies, shows, epsPerShow, kidShows, epsPerKid int, sameTimestamp bool) {
	t.Helper()
	ctx := context.Background()
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var pr int64
		if err := tx.QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&pr); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, label, kind, path, health)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', 'Lib', 'movie', '/lib', 'ok')`); err != nil {
			return err
		}
		var lfID int64
		if err := tx.QueryRow("SELECT last_insert_rowid()").Scan(&lfID); err != nil {
			return err
		}
		stTitle, err := tx.Prepare(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, gate_driver, name, sort_name, aliases, source_ids, metadata_source, new_parts_policy, release_gate, music_types, why_added, artwork, status, state, rating, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, 'none', ?, ?, '[]', '{}', 'tmdb', 'all', 'released', '[]', 'by_hand', '[]', 'released', 'active', ?, 1)`)
		if err != nil {
			return err
		}
		defer stTitle.Close()
		stVer, err := tx.Prepare(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, 'Main', ?, ?, 'f', 1, 1)`)
		if err != nil {
			return err
		}
		defer stVer.Close()
		stPart, err := tx.Prepare(`INSERT INTO parts (created_at, created_by, updated_at, updated_by, title_id, kind, number, name)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, 'season', 1, 'Season 1')`)
		if err != nil {
			return err
		}
		defer stPart.Close()
		stItem, err := tx.Prepare(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, part_id, kind, name)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stItem.Close()
		stFile, err := tx.Prepare(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, size, state, role, origin, placed_by, added_at)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, 1000, ?, 'main', 'adopted', 'move', ?)`)
		if err != nil {
			return err
		}
		defer stFile.Close()
		stSlot, err := tx.Prepare(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, file_id, state)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, ?, 'in_library')`)
		if err != nil {
			return err
		}
		defer stSlot.Close()

		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		seq := 0
		nextTS := func() string {
			seq++
			if sameTimestamp {
				return database.FormatTime(base)
			}
			return database.FormatTime(base.Add(time.Duration(seq) * time.Second))
		}

		// Older movies first so a Movies-only filter misses the newest 4000 files.
		for m := range movies {
			r, err := stTitle.Exec("movie", fmt.Sprintf("Movie %d", m), fmt.Sprintf("movie %d", m), "PG-13")
			if err != nil {
				return err
			}
			tid, _ := r.LastInsertId()
			rv, err := stVer.Exec(tid, pr, lfID)
			if err != nil {
				return err
			}
			vid, _ := rv.LastInsertId()
			ri, err := stItem.Exec(tid, nil, "movie", fmt.Sprintf("Movie %d", m))
			if err != nil {
				return err
			}
			iid, _ := ri.LastInsertId()
			rf, err := stFile.Exec(vid, fmt.Sprintf("m%d.mkv", m), "present", nextTS())
			if err != nil {
				return err
			}
			fid, _ := rf.LastInsertId()
			if _, err := stSlot.Exec(iid, vid, fid); err != nil {
				return err
			}
		}

		insertShow := func(prefix, rating string, count, eps int) error {
			for sh := range count {
				r, err := stTitle.Exec("show", fmt.Sprintf("%s %d", prefix, sh), fmt.Sprintf("%s %d", prefix, sh), rating)
				if err != nil {
					return err
				}
				tid, _ := r.LastInsertId()
				rv, err := stVer.Exec(tid, pr, lfID)
				if err != nil {
					return err
				}
				vid, _ := rv.LastInsertId()
				rp, err := stPart.Exec(tid)
				if err != nil {
					return err
				}
				pid, _ := rp.LastInsertId()
				var sharedFID int64
				for ep := range eps {
					ri, err := stItem.Exec(tid, pid, "episode", fmt.Sprintf("Ep %d", ep))
					if err != nil {
						return err
					}
					iid, _ := ri.LastInsertId()
					var fid int64
					// Share one file across two episode slots on the first show to exercise tie-breaking by s.id DESC.
					if sh == 0 && ep == 1 && sharedFID != 0 {
						fid = sharedFID
					} else {
						state := "present"
						if sh == 0 && ep == 2 {
							state = "replaced"
						}
						rf, err := stFile.Exec(vid, fmt.Sprintf("%s_%d_%d.mkv", prefix, sh, ep), state, nextTS())
						if err != nil {
							return err
						}
						fid, _ = rf.LastInsertId()
						if sh == 0 && ep == 0 {
							sharedFID = fid
						}
					}
					if _, err := stSlot.Exec(iid, vid, fid); err != nil {
						return err
					}
				}
			}
			return nil
		}

		if err := insertShow("KidShow", "TV-Y", kidShows, epsPerKid); err != nil {
			return err
		}
		return insertShow("Show", "TV-MA", shows, epsPerShow)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertArrivalsParity(t *testing.T, db *sql.DB, label, where string, args []any, wantCount int) {
	t.Helper()
	ctx := context.Background()
	got, err := homeArrivalsRows(ctx, db, where, args)
	if err != nil {
		t.Fatalf("%s homeArrivalsRows: %v", label, err)
	}
	want, err := scanHomeArrivalRows(ctx, db, homeArrivalsTitlesSQL(where), args...)
	if err != nil {
		t.Fatalf("%s baseline query: %v", label, err)
	}
	if len(got) != wantCount {
		t.Fatalf("%s count: got %d, want %d", label, len(got), wantCount)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s rows differed from titles-first baseline (got %d rows, want %d rows)", label, len(got), len(want))
	}
}

func TestHomeArrivalsPlanParityAndEdgeCases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("small_db_unbounded_files_first", func(t *testing.T) {
		t.Parallel()
		s, err := database.Open(t.TempDir(), database.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		seedArrivalsBenchDB(t, s, 20, 3, 10, 2, 5, false)

		allWhere, allArgs := homeWhere([]string{"movie", "show", "artist"}, metadata.View{})
		assertArrivalsParity(t, s.Read(), "small_all", allWhere, allArgs, 58)
	})

	t.Run("large_db_bounded_and_fallbacks", func(t *testing.T) {
		t.Parallel()
		s, err := database.Open(t.TempDir(), database.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		// 450 older movies + 50 TV-Y episodes + 4100 newer TV-MA episodes = 4600 present main files (> 4000).
		seedArrivalsBenchDB(t, s, 450, 41, 100, 5, 10, false)
		db := s.Read()

		allWhere, allArgs := homeWhere([]string{"movie", "show", "artist"}, metadata.View{})
		assertArrivalsParity(t, db, "all_kinds", allWhere, allArgs, homeArrivalsLimit)

		showsWhere, showsArgs := homeWhere([]string{"show"}, metadata.View{})
		assertArrivalsParity(t, db, "shows_only", showsWhere, showsArgs, homeArrivalsLimit)

		moviesWhere, moviesArgs := homeWhere([]string{"movie"}, metadata.View{})
		assertArrivalsParity(t, db, "movies_only", moviesWhere, moviesArgs, 450)

		kidWhere, kidArgs := homeWhere([]string{"show"}, metadata.View{Max: "TV-Y"})
		assertArrivalsParity(t, db, "kid_tvy", kidWhere, kidArgs, 49)

		musicWhere, musicArgs := homeWhere([]string{"artist"}, metadata.View{})
		assertArrivalsParity(t, db, "music_only", musicWhere, musicArgs, 0)

		// Also verify homeArrivals itself succeeds end to end.
		cards, err := homeArrivals(ctx, db, allWhere, allArgs, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
		if err != nil || len(cards) == 0 {
			t.Fatalf("homeArrivals failed: cards=%d err=%v", len(cards), err)
		}
	})

	t.Run("mass_timestamp_tie_falls_back_cleanly", func(t *testing.T) {
		t.Parallel()
		s, err := database.Open(t.TempDir(), database.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		seedArrivalsBenchDB(t, s, 100, 44, 100, 0, 0, true)

		allWhere, allArgs := homeWhere([]string{"movie", "show", "artist"}, metadata.View{})
		assertArrivalsParity(t, s.Read(), "mass_tie", allWhere, allArgs, homeArrivalsLimit)
	})
}
