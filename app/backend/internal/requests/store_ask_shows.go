package requests

// Statements of ask_shows.go. The text is the exact SQL the server runs.
const (
	askShowSQL        = "SELECT keep_up_to_date, new_parts_policy, season_choice FROM titles WHERE id = ?"
	askShowSQL2       = "INSERT INTO ask_people (ask_id, user_id, asked_at, counted) VALUES (?, ?, ?, 1)"
	joinWiderWithSQL  = "SELECT count(*) FROM ask_people WHERE ask_id = ? AND user_id = ?"
	joinWiderWithSQL2 = "INSERT INTO ask_people (ask_id, user_id, asked_at, counted) VALUES (?, ?, ?, 1)"
	regularSeasonsSQL = "SELECT number FROM parts WHERE title_id = ? AND kind = 'season' AND number > 0 AND dropped_at IS NULL ORDER BY number"
	notKeptSQL        = "SELECT keep_up_to_date FROM titles WHERE id = ?"
	notKeptSQL2       = "SELECT keep_up_to_date FROM parts WHERE title_id = ? AND kind = 'season' AND number = ?"
	showReadySQL      = `SELECT count(*), coalesce(sum(CASE WHEN s.state IN ('in_library', 'better_wanted') THEN 1 ELSE 0 END), 0)
		FROM items i JOIN parts p ON p.id = i.part_id
		LEFT JOIN slots s ON s.item_id = i.id AND s.version_id = ?
		WHERE i.title_id = ? AND i.kind = 'episode' AND i.dropped_at IS NULL AND (`
	addShowForAskSQL  = "SELECT keep_up_to_date FROM titles WHERE id = ?"
	addShowForAskSQL2 = "SELECT keep_up_to_date FROM parts WHERE title_id = ? AND kind = 'season' AND number = ?"
	readyShowsSQL     = `kind = 'show' AND state = 'approved' AND title_id IS NOT NULL AND future_only = 0
		AND EXISTS (SELECT 1 FROM items i CROSS JOIN slots sl ON sl.item_id = i.id WHERE i.title_id = asks.title_id AND sl.state IN ('in_library', 'better_wanted'))
		ORDER BY id`
)

// ownedSeasonSQL counts, in a season of a show, the episodes with a file
// on disk in the Version, the aired ones with and without one, and the
// ones with no air date (not out yet) without and with one.
// ownedEpisodeSQL does the same for one episode of it.
const (
	filePresentSQL = `EXISTS (SELECT 1 FROM files f WHERE f.id = s.file_id AND f.state = 'present')`
	ownedSeasonSQL = `SELECT coalesce(sum(CASE WHEN ` + filePresentSQL + ` THEN 1 ELSE 0 END), 0),
	coalesce(sum(CASE WHEN ` + filePresentSQL + ` AND i.air_date IS NOT NULL AND i.air_date <= ? THEN 1 ELSE 0 END), 0),
	coalesce(sum(CASE WHEN NOT ` + filePresentSQL + ` AND i.air_date IS NOT NULL AND i.air_date <= ? THEN 1 ELSE 0 END), 0),
	coalesce(sum(CASE WHEN NOT ` + filePresentSQL + ` AND i.air_date IS NULL THEN 1 ELSE 0 END), 0),
	coalesce(sum(CASE WHEN ` + filePresentSQL + ` AND i.air_date IS NULL THEN 1 ELSE 0 END), 0)
	FROM items i JOIN parts p ON p.id = i.part_id
	LEFT JOIN slots s ON s.item_id = i.id AND s.version_id = ?
	WHERE i.title_id = ? AND i.kind = 'episode' AND i.dropped_at IS NULL AND p.number = ?`
	ownedEpisodeSQL = ownedSeasonSQL + ` AND json_extract(i.numbers, '$.episode') = ?`
)
