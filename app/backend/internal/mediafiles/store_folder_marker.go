package mediafiles

import (
	"context"
	"database/sql"
	"errors"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// FolderMarker is the name of the marker file HolyArrs put in a Library
// folder, "" when it put none there. It is kept out of LibraryFolder, so
// saving a folder's settings never writes an old name back.
func FolderMarker(ctx context.Context, db database.Querier, folderID int64) (string, error) {
	var name string
	err := db.QueryRowContext(ctx, "SELECT marker FROM library_folders WHERE id = ?", folderID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// SetFolderMarker stores the name of a Library folder's marker file.
func SetFolderMarker(ctx context.Context, st *database.Store, folderID int64, name string) error {
	return st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE library_folders SET marker = ? WHERE id = ?", name, folderID)
		return err
	})
}

// SetFolderHealth stores a Library folder's health, unless another check changed
// it since lf was read. One that is ok again counts as not checked yet, so the
// next check is a full one.
func SetFolderHealth(ctx context.Context, st *database.Store, lf LibraryFolder, health, reason string) error {
	return st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE library_folders SET health = ?, health_reason = ?,
			health_checked_at = CASE ? WHEN 'ok' THEN NULL ELSE health_checked_at END WHERE id = ? AND health_reason = ?`,
			health, reason, health, lf.ID, lf.HealthReason)
		return err
	})
}
