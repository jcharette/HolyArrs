package mediafiles

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// DiskFolderFiles are the present and missing Files of a Library folder's
// titles still in the Library.
func DiskFolderFiles(ctx context.Context, db database.Lister, folderID int64) ([]File, error) {
	return database.Select[File](ctx, db, "files", `state IN ('present', 'missing') AND version_id IN
		(SELECT v.id FROM versions v JOIN titles t ON t.id = v.title_id WHERE t.state != 'removed' AND v.library_folder_id = ?) ORDER BY id`, folderID)
}

// TitlesWithoutFiles counts the titles using a Library folder that have no
// present or missing File anywhere.
func TitlesWithoutFiles(ctx context.Context, db database.Querier, folderID int64) (n int, err error) {
	err = db.QueryRowContext(ctx, `SELECT count(DISTINCT t.id) FROM versions v JOIN titles t ON t.id = v.title_id
		WHERE v.library_folder_id = ? AND t.state != 'removed' AND NOT EXISTS (SELECT 1 FROM files f JOIN versions w ON w.id = f.version_id
			WHERE w.title_id = t.id AND f.state IN ('present', 'missing'))`, folderID).Scan(&n)
	return n, err
}

// FolderFilePaths are the paths of up to limit Files the Library knows in a
// Library folder, those recorded present first.
func FolderFilePaths(ctx context.Context, db database.Lister, folderID int64, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.relative_path FROM files f JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE v.library_folder_id = ? AND t.state != 'removed' AND f.state IN ('present', 'missing') ORDER BY f.state = 'missing', f.id LIMIT ?`, folderID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// FilePlace is where one File should be on disk.
type FilePlace struct {
	Title, Root, Path string
	FolderID          int64
}

// TitleFilePlaces are where a title's present and missing Files should be,
// in every Library folder.
func TitleFilePlaces(ctx context.Context, db database.Lister, titleID int64) ([]FilePlace, error) {
	rows, err := db.QueryContext(ctx, `SELECT t.name, l.path, f.relative_path, l.id FROM files f
		JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id JOIN library_folders l ON l.id = v.library_folder_id
		WHERE t.id = ? AND f.state IN ('present', 'missing')`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FilePlace
	for rows.Next() {
		var p FilePlace
		if err := rows.Scan(&p.Title, &p.Root, &p.Path, &p.FolderID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
