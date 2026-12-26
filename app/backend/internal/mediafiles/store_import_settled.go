package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
)

// waitingSlotsSQL picks the Slots in the JSON list ?2 (the download's
// Slots) that still have no file
// and are still wanted: what a partly done import leaves waiting.
const waitingSlotsSQL = `SELECT s.id FROM slots s JOIN items it ON it.id = s.item_id LEFT JOIN parts p ON p.id = it.part_id
	WHERE s.id IN (SELECT value FROM json_each(?2))
	AND s.file_id IS NULL AND COALESCE(s.keep_up_to_date, it.keep_up_to_date = 1 AND (p.id IS NULL OR p.keep_up_to_date = 1)) = 1
	AND s.state NOT IN ('in_library', 'removed', 'rejected')
	ORDER BY s.id`

// unfilledSlotsSQL picks the Slots in ?2 with no file that are not in the
// Library, removed or rejected. A failed import holds its download until
// these are gone: the files may still be imported by hand, so an episode
// that is merely unmonitored keeps the hold (movies are never monitored
// that way).
const unfilledSlotsSQL = `SELECT s.id FROM slots s WHERE s.id IN (SELECT value FROM json_each(?2))
	AND s.file_id IS NULL AND s.state NOT IN ('in_library', 'removed', 'rejected')
	ORDER BY s.id`

// ImportSettled reports whether the newest import of the download is done
// and nothing about it is still at work or waiting for a person: no import
// planned, approved or placing, and no Slot of it importing or needing a
// decision. An import cut short is not at work once no Slot points at the
// download any more. A partly done import counts as settled once none of its
// episodes still waits: a later import filled them, or the person
// stopped wanting them. A failed import is settled once every Slot of it
// was filled from elsewhere, removed or rejected, so its download is not
// held forever. A pack with an episode still waiting for this download is
// not settled, even when its newest import is done: episodes can be imported
// one by one as each finishes. slotIDs are the download's Slots.
func ImportSettled(ctx context.Context, db *sql.DB, downloadID int64, slotIDs []int64) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT COALESCE(
		CASE (SELECT i.state FROM imports i WHERE i.download_id = ?1 ORDER BY i.id DESC LIMIT 1)
			WHEN 'done' THEN 1
			WHEN 'partly_done' THEN NOT EXISTS (`+waitingSlotsSQL+`)
			WHEN 'failed' THEN json_array_length(?2) > 0 AND NOT EXISTS (`+unfilledSlotsSQL+`)
			ELSE 0 END
		AND NOT EXISTS (SELECT 1 FROM imports i WHERE i.download_id = ?1 AND (i.state IN ('planned', 'waiting_for_you')
			OR i.state IN ('approved', 'placing') AND EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = ?1)))
		AND NOT EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = ?1 AND s.state IN ('importing', 'needs_a_decision'))
		AND NOT (json_array_length(?2) > 1 AND EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = ?1 AND s.state = 'downloading' AND s.id IN (SELECT value FROM json_each(?2)))), 0)`,
		downloadID, slotList(slotIDs)).Scan(&ok)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return ok, err
}

// ImportRefused reports whether the newest import of the download refused
// it, no import of it placed a file or was cut short placing one, and
// nothing about it is at work, waiting for a person, or an episode of a pack
// still to be imported. Only then may the
// download leave its Downloader because it was refused: its files back
// nothing in the Library. slotIDs are the download's Slots.
func ImportRefused(ctx context.Context, db *sql.DB, downloadID int64, slotIDs []int64) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT i.state FROM imports i WHERE i.download_id = ?1 ORDER BY i.id DESC LIMIT 1) = 'rejected', 0)
		AND NOT EXISTS (SELECT 1 FROM imports i WHERE i.download_id = ?1 AND i.state NOT IN ('failed', 'rejected'))
		AND NOT EXISTS (SELECT 1 FROM imports i, json_each(i.result) r WHERE i.download_id = ?1 AND json_extract(r.value, '$.outcome') IN ('placed', 'placing'))
		AND NOT EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = ?1 AND s.state IN ('importing', 'needs_a_decision'))
		AND NOT (json_array_length(?2) > 1 AND EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = ?1 AND s.state = 'downloading'))`, downloadID, slotList(slotIDs)).Scan(&ok)
	return ok, err
}

// ImportRunning reports whether HolyArrs is placing the download's files: its
// import Job runs, a Slot of it is importing, or an import of it was cut
// short and a Slot still waits for this download. An import cut short that no
// Slot waits for any more (its retry was refused, the person stopped looking,
// or the Slot got its file elsewhere) never goes on, although its row stays
// placing. onCard says it was cut short and waits on a card instead: until
// the holding clean-up does, only another try brings back an old copy it set
// aside.
func ImportRunning(ctx context.Context, db *sql.DB, downloadID int64) (running, onCard bool, err error) {
	if running, err = jobs.RunningFor(ctx, db, "import_download", []int64{downloadID}); running || err != nil {
		return running, false, err
	}
	err = db.QueryRowContext(ctx, `WITH cut AS (SELECT EXISTS (SELECT 1 FROM imports WHERE download_id = ?1 AND state IN ('approved', 'placing')) AS short)
		SELECT COALESCE(max(s.state = 'importing' OR cut.short AND s.state IN ('downloading', 'stalled')), 0),
			COALESCE(max(cut.short AND s.state = 'needs_a_decision'), 0)
		FROM slots s, cut WHERE s.active_download_id = ?1`, downloadID).Scan(&running, &onCard)
	return running, onCard, err
}

// CleanupWaiting lists, per download whose newest import is partly done or failed,
// the Slots still waiting for a file: seeding cleanup holds the download
// until they are filled or no longer wanted. slots maps each download to
// its Slots. Downloads with nothing waiting are left out.
func CleanupWaiting(ctx context.Context, db *sql.DB, slots map[int64][]int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	if len(slots) == 0 {
		return out, nil
	}
	dlIDs := make([]int64, 0, len(slots))
	for id := range slots {
		dlIDs = append(dlIDs, id)
	}
	latestRows, err := db.QueryContext(ctx, `SELECT i.download_id, i.state
		FROM imports i
		JOIN (
			SELECT download_id, max(id) AS max_id
			FROM imports
			WHERE download_id IN (SELECT value FROM json_each(?))
			GROUP BY download_id
		) latest ON latest.max_id = i.id
		WHERE i.state IN ('partly_done', 'failed')`, slotList(dlIDs))
	if err != nil {
		return out, err
	}
	states := map[int64]string{}
	for latestRows.Next() {
		var id int64
		var st string
		if err := latestRows.Scan(&id, &st); err != nil {
			latestRows.Close()
			return out, err
		}
		states[id] = st
	}
	latestRows.Close()
	if err := latestRows.Err(); err != nil {
		return out, err
	}
	for id, st := range states {
		slotIDs := slots[id]
		q := waitingSlotsSQL
		if st == "failed" {
			q = unfilledSlotsSQL
		}
		rows, err := db.QueryContext(ctx, q, id, slotList(slotIDs))
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var s int64
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return out, err
			}
			out[id] = append(out[id], s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// slotList is the JSON list the waiting-Slots query reads.
func slotList(ids []int64) string {
	if ids == nil {
		ids = []int64{}
	}
	b, _ := json.Marshal(ids)
	return string(b)
}
