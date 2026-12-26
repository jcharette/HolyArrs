package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// FileRules are the user settings for holding replaced files and free space.
type FileRules struct {
	HoldingDays int `json:"holding_days"`
	// DeleteAtOnce removes a deleted or replaced File for good as soon as
	// its move to the holding folder is recorded.
	DeleteAtOnce       bool `json:"delete_at_once"`
	MinFreeMB          int  `json:"min_free_mb"`
	SkipFreeSpaceCheck bool `json:"skip_free_space_check"`
	// UnkeepDeletedMovies and UnkeepDeletedEpisodes turn Keep up to date off
	// for a movie or an episode whose file a rescan finds gone, as the old
	// apps' "unmonitor deleted" switch does, so nothing looks for it again.
	UnkeepDeletedMovies   bool `json:"unkeep_deleted_movies"`
	UnkeepDeletedEpisodes bool `json:"unkeep_deleted_episodes"`
	// LookAgainDeletedMovies and LookAgainDeletedEpisodes make what such a
	// file filled wanted again, as the old apps do with their switch off.
	// Each is the third choice beside its Unkeep switch, never on with it.
	LookAgainDeletedMovies   bool `json:"look_again_deleted_movies"`
	LookAgainDeletedEpisodes bool `json:"look_again_deleted_episodes"`
	// UnkeepDeletedTracks and LookAgainDeletedTracks are the same choice
	// for music tracks (Lidarr's "unmonitor deleted tracks"). Look again is
	// the default, as Lidarr does with its switch off.
	UnkeepDeletedTracks    bool `json:"unkeep_deleted_tracks"`
	LookAgainDeletedTracks bool `json:"look_again_deleted_tracks"`
	// IDFiles says which ID files each show and movie folder gets, so a
	// media server matches it by id: off, plex (.plexmatch), nfo
	// (tvshow.nfo, movie.nfo) or both.
	IDFiles string `json:"id_files"`
}

var (
	ErrMinFree     = errors.New("min_free_mb must be between 100 and 1048576")
	ErrHoldingDays = errors.New("holding_days must be between 0 (keep) and 3650")
	ErrIDFiles     = errors.New("id_files must be off, plex, nfo or both")
	ErrDeleted     = errors.New("stop looking and look again can't both be on for deleted movies, episodes or tracks")
)

// idFileModes are the values of FileRules.IDFiles.
var idFileModes = map[string]bool{"off": true, "plex": true, "nfo": true, "both": true}

// DefaultFileRules returns the rules used before the user changes them.
func DefaultFileRules() FileRules { return FileRules{HoldingDays: 7, MinFreeMB: 100, IDFiles: "off", LookAgainDeletedTracks: true} }

// Validate reports whether the rules are in range.
func (r FileRules) Validate() error {
	if r.MinFreeMB < 100 || r.MinFreeMB > 1<<20 {
		return ErrMinFree
	}
	if r.HoldingDays < 0 || r.HoldingDays > 3650 {
		return ErrHoldingDays
	}
	if r.IDFiles != "" && !idFileModes[r.IDFiles] {
		return ErrIDFiles
	}
	if r.UnkeepDeletedMovies && r.LookAgainDeletedMovies || r.UnkeepDeletedEpisodes && r.LookAgainDeletedEpisodes || r.UnkeepDeletedTracks && r.LookAgainDeletedTracks {
		return ErrDeleted
	}
	return nil
}

// ReadFileRules loads the saved rules, or the defaults.
func ReadFileRules(ctx context.Context, db database.Lister) (FileRules, error) {
	r := DefaultFileRules()
	rows, err := db.QueryContext(ctx, "SELECT key, value FROM settings WHERE grp = 'where_files_go' AND key IN ('holding_days', 'delete_at_once', 'min_free_mb', 'skip_free_space_check', 'unkeep_deleted_movies', 'unkeep_deleted_episodes', 'look_again_deleted_movies', 'look_again_deleted_episodes', 'unkeep_deleted_tracks', 'look_again_deleted_tracks', 'id_files')")
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return r, err
		}
		n, nerr := strconv.Atoi(v)
		switch k {
		case "holding_days":
			if nerr == nil && n >= 0 && n <= 3650 {
				r.HoldingDays = n
			}
		case "delete_at_once":
			r.DeleteAtOnce = v == "true"
		case "min_free_mb":
			if nerr == nil && n >= 100 && n <= 1<<20 {
				r.MinFreeMB = n
			}
		case "skip_free_space_check":
			r.SkipFreeSpaceCheck = v == "true"
		case "unkeep_deleted_movies":
			r.UnkeepDeletedMovies = v == "true"
		case "unkeep_deleted_episodes":
			r.UnkeepDeletedEpisodes = v == "true"
		case "look_again_deleted_movies":
			r.LookAgainDeletedMovies = v == "true"
		case "look_again_deleted_episodes":
			r.LookAgainDeletedEpisodes = v == "true"
		case "unkeep_deleted_tracks":
			r.UnkeepDeletedTracks = v == "true"
		case "look_again_deleted_tracks":
			r.LookAgainDeletedTracks = v == "true"
		case "id_files":
			if idFileModes[v] {
				r.IDFiles = v
			}
		}
	}
	return r, rows.Err()
}

// SaveFileRules validates and stores the rules. Each then function runs in
// the same transaction, so a caller can record the change with it.
func SaveFileRules(ctx context.Context, s *database.Store, r FileRules, by domain.Actor, then ...func(tx *sql.Tx) error) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if r.IDFiles == "" {
		r.IDFiles = "off"
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now())
		for k, v := range map[string]string{"holding_days": strconv.Itoa(r.HoldingDays), "min_free_mb": strconv.Itoa(r.MinFreeMB),
			"delete_at_once":        strconv.FormatBool(r.DeleteAtOnce),
			"skip_free_space_check": strconv.FormatBool(r.SkipFreeSpaceCheck), "unkeep_deleted_movies": strconv.FormatBool(r.UnkeepDeletedMovies),
			"unkeep_deleted_episodes": strconv.FormatBool(r.UnkeepDeletedEpisodes), "look_again_deleted_movies": strconv.FormatBool(r.LookAgainDeletedMovies),
			"look_again_deleted_episodes": strconv.FormatBool(r.LookAgainDeletedEpisodes), "unkeep_deleted_tracks": strconv.FormatBool(r.UnkeepDeletedTracks),
			"look_again_deleted_tracks": strconv.FormatBool(r.LookAgainDeletedTracks), "id_files": r.IDFiles} {
			if _, err := tx.Exec(`INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('where_files_go', ?, ?, ?, ?, ?, ?)
				ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
				k, v, now, actorText(by), now, actorText(by)); err != nil {
				return err
			}
		}
		for _, f := range then {
			if err := f(tx); err != nil {
				return err
			}
		}
		return nil
	})
}

// SpaceError is returned when a disk lacks room for an import.
type SpaceError struct {
	Dir              string
	Need, Keep, Free int64
	Rest             int64 // room the import needs beside this file before it is worth another try
}

// Error returns a message with the free and needed space.
func (e *SpaceError) Error() string {
	return fmt.Sprintf("not enough free space in %s: this file needs %d MB and %d MB must stay free, only %d MB are free",
		e.Dir, (e.Need+mib-1)/mib, e.Keep/mib, e.Free/mib)
}

const mib = 1 << 20

// MinFreeSpace is the default free space, in bytes, an import needs.
const MinFreeSpace = 100 << 20

var freeSpaceOf = FreeSpace

// CheckSpace fails when dir cannot hold size more bytes plus the default margin.
func CheckSpace(dir string, size int64) error { return CheckSpaceMin(dir, size, MinFreeSpace/mib) }

// CheckSpaceMin fails when dir cannot hold size more bytes plus minMB.
func CheckSpaceMin(dir string, size int64, minMB int) error {
	return checkSpaceReserved(existingDir(dir), size, 0, minMB)
}

func existingDir(dir string) string {
	for p := dir; ; {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		up := filepath.Dir(p)
		if up == p {
			return dir
		}
		p = up
	}
}

func checkSpaceReserved(dir string, size, reserved int64, minMB int) error {
	keep := int64(minMB) * mib
	free := freeSpaceOf(dir)
	if free >= 0 && free-reserved < size+keep {
		return &SpaceError{Dir: dir, Need: size, Keep: keep, Free: max(free-reserved, 0)}
	}
	return nil
}
