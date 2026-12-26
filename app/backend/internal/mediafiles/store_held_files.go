package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// KnownFilesIn counts the Files the Library knows in a Library folder: the
// present ones and the ones held under holdingPrefix (#1848, #1850). A title
// removed with its files left on disk no longer counts: the Library let go of
// those files, and someone may delete them later.
func KnownFilesIn(ctx context.Context, db database.Querier, libraryFolderID int64, holdingPrefix string) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE version_id IN (SELECT id FROM versions WHERE library_folder_id = ?)
		AND (state = 'present' AND version_id NOT IN (SELECT v.id FROM versions v JOIN titles t ON t.id = v.title_id WHERE t.state = 'removed')
			OR state IN ('gone', 'replaced') AND substr(relative_path, 1, ?) = ?)`,
		libraryFolderID, len(holdingPrefix), holdingPrefix).Scan(&n)
	return n, err
}

// HeldPathsIn lists the paths of the Files the Library knows as held under
// holdingPrefix in a Library folder, newest first.
func HeldPathsIn(ctx context.Context, db database.Querier, libraryFolderID int64, holdingPrefix string) ([]string, error) {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT json_group_array(relative_path) FROM (SELECT relative_path FROM files
		WHERE version_id IN (SELECT id FROM versions WHERE library_folder_id = ?)
		AND state IN ('gone', 'replaced') AND substr(relative_path, 1, ?) = ? ORDER BY id DESC)`,
		libraryFolderID, len(holdingPrefix), holdingPrefix).Scan(&raw); err != nil {
		return nil, err
	}
	var out []string
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

// FileMissedAt is the File the Library expects on disk at rel in a Library
// folder: a present one, or one a rescan marked missing, of a title still in
// the Library, and no other present File fills its Slots.
func FileMissedAt(ctx context.Context, db database.Lister, libraryFolderID int64, rel string) (File, bool, error) {
	fs, err := database.Select[File](ctx, db, "files", `lower(relative_path) = lower(?) AND relative_path = ? AND state IN ('present', 'missing')
		AND version_id IN (SELECT v.id FROM versions v JOIN titles t ON t.id = v.title_id WHERE v.library_folder_id = ? AND t.state != 'removed')
		AND NOT EXISTS (SELECT 1 FROM json_each(files.slot_ids) j JOIN slots s ON s.id = j.value JOIN files o ON o.id = s.file_id
			WHERE o.id != files.id AND o.state = 'present') ORDER BY id DESC LIMIT 1`, rel, rel, libraryFolderID)
	if err != nil || len(fs) == 0 {
		return File{}, false, err
	}
	return fs[0], true, nil
}

// MarkStuckHoldTx points an old copy that could not be put back at where it
// waits in the holding folder, marked so the clean-up keeps it, and frees the
// Slots that still named it (#1849).
func MarkStuckHoldTx(tx *sql.Tx, fileID int64, rel, now, who string) error {
	if _, err := tx.Exec("UPDATE files SET state = 'replaced', relative_path = ?, hold_unresolved = 1, updated_at = ?, updated_by = ? WHERE id = ?",
		rel, now, who, fileID); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE slots SET file_id = NULL, updated_at = ?, updated_by = ? WHERE file_id = ?", now, who, fileID)
	return err
}

// KnownFile is where a File is in its Library folder and how big it is.
type KnownFile struct {
	Path string
	Size int64
}

// PresentFilesIn lists the first Files the Library knows as present in a
// Library folder, up to limit. A removed title's files do not count.
func PresentFilesIn(ctx context.Context, db database.Querier, libraryFolderID int64, limit int) ([]KnownFile, error) {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT json_group_array(json_object('Path', relative_path, 'Size', size)) FROM (SELECT f.relative_path, f.size FROM files f
		JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE v.library_folder_id = ? AND t.state != 'removed' AND f.state = 'present' ORDER BY f.id LIMIT ?)`, libraryFolderID, limit).Scan(&raw); err != nil {
		return nil, err
	}
	var out []KnownFile
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

// PlacingTargets lists where imports that are not over yet put their files.
func PlacingTargets(ctx context.Context, db database.Querier) ([]string, error) {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT json_group_array(json_extract(p.value, '$.target_path')) FROM imports i, json_each(i.plan) p
		WHERE i.state = 'placing' AND json_extract(p.value, '$.target_path') != ''`).Scan(&raw); err != nil {
		return nil, err
	}
	var out []string
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}
