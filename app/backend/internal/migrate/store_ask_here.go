package migrate

import "encoding/json"

// coversSeasons is true for a request a that asks for at least the seasons
// given twice as a JSON list (empty: the whole show, or a movie).
const coversSeasons = ` AND a.future_only = 0 AND (json_array_length(a.seasons) = 0 AND json_array_length(a.episodes) = 0
	OR json_array_length(?) > 0 AND NOT EXISTS (SELECT 1 FROM json_each(?) w WHERE w.value NOT IN (SELECT value FROM json_each(a.seasons))))`

// askHere finds the request an imported one is already here as, 0 when none.
// It is the one an earlier import brought it in as, finished since or not,
// else it joins an open one. For a show either must ask for at least the same
// seasons, and a finished one joins none, so no season is lost.
func (r *run) askHere(key string, a *AskPlan, by int64) int64 {
	const open = `SELECT a.id FROM asks a WHERE a.kind = ? AND a.four_k = ? AND a.state IN ('asked', 'approved') AND (a.ref = ? OR (a.tmdb_id != '' AND a.tmdb_id = ?))`
	list, _ := json.Marshal(append([]int{}, a.Seasons...))
	seasons := string(list)
	if by > 0 {
		if id := r.id(`SELECT a.id FROM move_made mm JOIN moves mv ON mv.id = mm.move_id
			JOIN asks a ON a.id = CASE mm.what WHEN 'ask_person' THEN json_extract(mm.before, '$.ask_id') ELSE mm.row_id END
			JOIN ask_people p ON p.ask_id = a.id AND p.user_id = ? AND p.counted = 0
			WHERE mm.key = ? AND mm.what IN ('ask', 'ask_person', 'ask_claim') AND mv.state != 'undone'
			AND a.kind = ? AND a.ref = ? AND a.four_k = ? AND a.state IN ('asked', 'approved', 'available')`+coversSeasons+
			` ORDER BY mm.move_id DESC LIMIT 1`, by, key, a.Kind, a.Ref, a.FourK, seasons, seasons); id != 0 {
			return id
		}
	}
	if a.Kind != "show" {
		return r.id(open, a.Kind, a.FourK, a.Ref, a.IDs["tmdb"])
	}
	if a.Approved && a.Done {
		return 0
	}
	return r.id(open+coversSeasons+` ORDER BY a.id LIMIT 1`, a.Kind, a.FourK, a.Ref, a.IDs["tmdb"], seasons, seasons)
}
