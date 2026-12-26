package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"golang.org/x/text/language"
)

// Errors from changing Versions.
var (
	ErrVersionLabel      = errors.New("a Version needs a label of at most 40 characters that the title does not use yet")
	ErrVersionDownloader = errors.New("choose an active Downloader, or leave download routing automatic")
	ErrVersionCategory   = errors.New("a category is at most 100 characters and cannot be *")
	ErrMainVersion       = errors.New("the main Version cannot be removed")
	ErrVersionHasFiles   = errors.New("this Version still has files; remove them first")
	ErrTooManyVersions   = errors.New("at most 5 more Versions at once")
	ErrFileBack          = errors.New("this Version's file is on disk again; rescan the title first")
	ErrFolderUnread      = errors.New("the Library folder of this Version cannot be read or is empty; check that its drive is connected")
	ErrVersionBusy       = errors.New("this Version has a download or import under way; wait for it to finish or stop it first")
	// ErrVersionFolder says the folder a Version would get is another
	// title's folder in the same Library folder.
	// ErrFourKTaken says the title already has its 4K copy.
	ErrFourKTaken    = errors.New("this title already has a 4K Version")
	ErrVersionFolder = errors.New("another title in that Library folder already uses the folder this Version would get; choose another label or Library folder")
	// ErrNewEpisodes says new_episodes is not one of its three choices.
	ErrNewEpisodes = errors.New("new_episodes is follow, want or skip")
)

// What a Version does with an episode the show lists later.
const (
	NewEpisodesFollow = "follow" // as the episode and its season say
	NewEpisodesWant   = "want"   // wanted in this Version
	NewEpisodesSkip   = "skip"   // left out of this Version
)

// newEpisodesChoice reads a Version's choice for episodes listed later:
// follow (nil), want or skip.
func newEpisodesChoice(c string) (*string, error) {
	switch c {
	case NewEpisodesFollow, "":
		return nil, nil
	case NewEpisodesWant, NewEpisodesSkip:
		return &c, nil
	}
	return nil, ErrNewEpisodes
}

// checkedVersionDownloader keeps only a live Downloader selection. Zero
// means automatic routing; a removed or unknown Downloader cannot be pinned.
func checkedVersionDownloader(tx *sql.Tx, requested *int64) (*int64, error) {
	if requested == nil || *requested == 0 {
		return nil, nil
	}
	var removed bool
	err := tx.QueryRow("SELECT removed FROM downloaders WHERE id = ?", *requested).Scan(&removed)
	if errors.Is(err, sql.ErrNoRows) || err == nil && removed {
		return nil, ErrVersionDownloader
	}
	if err != nil {
		return nil, err
	}
	id := *requested
	return &id, nil
}

// versionCategory trims a Version's category. "*" stands for every item on a
// Downloader, so it cannot name one.
func versionCategory(c string) (string, error) {
	c = strings.TrimSpace(c)
	// qBittorrent takes at most 64 and reads a slash as a subcategory.
	if c == "*" || utf8.RuneCountInString(c) > 64 || strings.ContainsAny(c, `/\`) || strings.ContainsFunc(c, unicode.IsControl) {
		return "", ErrVersionCategory
	}
	return c, nil
}

// VersionInput is one more wanted copy of a title, such as "4K". Zero
// values take the main Version's Pick rules and Library folder.
type VersionInput struct {
	Label           string   `json:"label"`
	FolderName      string   `json:"folder_name,omitempty"`
	PickRulesID     int64    `json:"pick_rules_id"`
	LibraryFolderID int64    `json:"library_folder_id"`
	KeepUpToDate    *bool    `json:"keep_up_to_date"`
	Edition         string   `json:"edition"`
	AudioLanguages  []string `json:"audio_languages"`
	// DownloaderID pins this Version to one active Downloader; 0 or empty
	// keeps the usual automatic selection.
	DownloaderID *int64 `json:"downloader_id"`
	// Category is the Downloader category for this Version's downloads; empty
	// uses the Downloader's own.
	Category string `json:"category"`
	// NewEpisodes is "follow" (or empty), "want" or "skip": see
	// mediafiles.Version.
	NewEpisodes string `json:"new_episodes"`
	// FourK makes it the title's 4K copy. A copy labelled 4K or on Pick
	// rules named 4K is the 4K copy too when the title has none yet.
	FourK bool `json:"four_k"`
	// AskLine marks the copy as the one a request line kept as its own
	// copy asked for. Only approving a request sets it.
	AskLine string `json:"-"`
	// ExistingFolder keeps FolderName as a folder already on disk, named
	// as another app named it (a colon or a question mark included), as
	// adopting a folder does. Only the move from other apps sets it.
	ExistingFolder bool `json:"-"`
	// SkipOwned is for a show's new Version in another Library folder
	// (#1620): each episode a present file of another Version already holds
	// is switched off for this Version, every other episode is wanted
	// whatever its season's switch says, and the show is kept up to date.
	// The new folder then gets only what is missing and what comes later.
	SkipOwned bool `json:"skip_owned"`
	// SharedWith is the Version of the same movie whose folder this one
	// shares (#1790): two cuts in one folder. Both then own only their own
	// file. Only a leftover made its own Version sets it.
	SharedWith int64 `json:"-"`
}

// VersionChange is an edit of one Version.
type VersionChange struct {
	Label          *string   `json:"label"`
	PickRulesID    *int64    `json:"pick_rules_id"`
	KeepUpToDate   *bool     `json:"keep_up_to_date"`
	Edition        *string   `json:"edition"`
	AudioLanguages *[]string `json:"audio_languages"`
	// DownloaderID changes the Version's pin; 0 clears it and resumes automatic selection.
	DownloaderID *int64 `json:"downloader_id"`
	// Category changes the Version's category; "" goes back to the Downloader's.
	Category *string `json:"category"`
	// NewEpisodes is "follow", "want" or "skip": see mediafiles.Version.
	NewEpisodes *string `json:"new_episodes"`
}

// cleanLabel checks a Version label, which also names a folder ("<show>
// [label]"): at most 40 bytes of plain text, no path or wildcard
// characters, no brackets, no control, direction or zero-width
// characters, no trailing dot, and not a name Windows keeps for devices.
func CleanLabel(l string) (string, error) {
	l = strings.TrimSpace(l)
	if l == "" || len(l) > 40 || !utf8.ValidString(l) || strings.ContainsAny(l, `/\:*?"<>|[]`) || strings.HasSuffix(l, ".") {
		return "", ErrVersionLabel
	}
	for _, r := range l {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			// Cf holds the direction marks and overrides and the zero-width characters.
			return "", ErrVersionLabel
		}
	}
	if reservedName(l) {
		return "", ErrVersionLabel
	}
	return l, nil
}

// reservedName is a device name Windows keeps (CON, NUL, COM1, LPT1, ...),
// also with an extension.
func reservedName(l string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(l), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}

// labelTaken reports whether the title has another Version with this label (any case).
func labelTaken(tx *sql.Tx, titleID, exceptID int64, label string) (bool, error) {
	var n int
	err := tx.QueryRow("SELECT count(*) FROM versions WHERE title_id = ? AND id != ? AND lower(label) = lower(?)", titleID, exceptID, label).Scan(&n)
	return n > 0, err
}

// checkVersionFolder finds and checks a Library folder for a new Version.
// A show's Version needs a show Library folder; every other title a movie one.
func CheckVersionFolder(ctx context.Context, db database.Querier, id int64, titleKind string, downloadPaths []string) (mediafiles.LibraryFolder, error) {
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", id, &lf); errors.Is(err, database.ErrNotFound) {
		return lf, ErrNoFolder
	} else if err != nil {
		return lf, err
	}
	if titleKind == "show" {
		if lf.Kind != "show" {
			return lf, ErrNotShowFolder
		}
	} else if lf.Kind != "movie" {
		return lf, ErrNotMovieFolder
	}
	if h := CheckUse(lf, downloadPaths); !h.Usable() {
		return lf, &FolderError{Health: h}
	}
	return lf, nil
}

// addVersionTx adds a Version and one Slot per Item of the title. The Slot
// state follows the title's Release gate. When another Version of the title
// already sits in the same Library folder, the folder name gets the label in
// brackets so the copies never share a folder.
func AddVersionTx(ctx context.Context, tx *sql.Tx, t mediafiles.Title, in VersionInput, now time.Time, by domain.Actor) (mediafiles.Version, error) {
	var v mediafiles.Version
	label, err := CleanLabel(in.Label)
	if err != nil {
		return v, err
	}
	if taken, err := labelTaken(tx, t.ID, 0, label); err != nil {
		return v, err
	} else if taken {
		return v, ErrVersionLabel
	}
	mains, err := database.Select[mediafiles.Version](ctx, tx, "versions", "title_id = ? ORDER BY is_main DESC, id LIMIT 1", t.ID)
	if err != nil {
		return v, err
	}
	if len(mains) == 0 {
		return v, database.ErrNotFound
	}
	main := mains[0]
	later, err := newEpisodesChoice(in.NewEpisodes)
	if err != nil {
		return v, err
	}
	edition, audio, err := copyChoices(t.Kind, in.Edition, in.AudioLanguages)
	if err != nil {
		return v, fmt.Errorf("%w: %v", ErrCopyChoice, err)
	}
	if in.PickRulesID == 0 {
		in.PickRulesID = main.PickRulesID
	} else if err := PickRulesFor(tx, &in.PickRulesID, t.Kind); err != nil {
		return v, err
	}
	if in.LibraryFolderID == 0 {
		in.LibraryFolderID = main.LibraryFolderID
	}
	keep := t.KeepUpToDate
	if in.KeepUpToDate != nil {
		keep = *in.KeepUpToDate
	}
	folder := main.FolderName
	flat := mediafiles.FolderFlat(ctx, tx, in.LibraryFolderID)
	if folder == "" && !flat {
		// The main copy is a loose file; this one gets a folder.
		year := 0
		if t.Year != nil {
			year = *t.Year
		}
		ns, err := mediafiles.ReadNaming(ctx, tx)
		if err != nil {
			return v, err
		}
		folder = mediafiles.Folder(ns, mediafiles.NameFacts{Title: t.Name, Year: year})
	}
	var shared int
	if err := tx.QueryRow("SELECT count(*) FROM versions WHERE title_id = ? AND library_folder_id = ?", t.ID, in.LibraryFolderID).Scan(&shared); err != nil {
		return v, err
	}
	if shared > 0 {
		folder += " [" + label + "]"
	}
	if in.FolderName != "" {
		folder = strings.TrimSpace(in.FolderName)
		if folder != in.FolderName || !(customFolderOK(folder) || in.ExistingFolder && ExistingVersionFolderOK(folder)) {
			return v, ErrVersionFolder
		}
	}
	share := false
	if in.SharedWith != 0 {
		with, err := versionOf(ctx, tx, t.ID, in.SharedWith)
		if err != nil {
			return v, err
		}
		if t.Kind != "movie" || with.FolderName == "" || with.LibraryFolderID != in.LibraryFolderID {
			return v, ErrVersionFolder
		}
		folder, share = with.FolderName, true
	}
	// A flat Library folder keeps every copy as a file directly in it: no
	// folder of its own, told apart by file name.
	if flat && in.FolderName == "" && !share {
		folder = ""
	}
	// Every Version gets a separate folder within a Library folder.
	var clash int
	if folder == "" {
		if !flat {
			return v, ErrVersionFolder
		}
		// A removed title's Versions no longer hold their folders, as an undone
		// import leaves them, so the folder can be used again.
	} else if err := tx.QueryRow(`SELECT count(*) FROM versions WHERE library_folder_id = ? AND lower(folder_name) = lower(?)
		AND title_id IN (SELECT id FROM titles WHERE state != 'removed') AND (? = 0 OR title_id != ?)`, in.LibraryFolderID, folder, share, t.ID).Scan(&clash); err != nil {
		return v, err
	}
	if share && clash == 0 {
		// Every Version of this movie in the folder now owns only its file,
		// so a rescan or a rename never takes the other cut for its own.
		if _, err := tx.ExecContext(ctx, `UPDATE versions SET shared_folder = 1 WHERE title_id = ? AND library_folder_id = ? AND lower(folder_name) = lower(?)`,
			t.ID, in.LibraryFolderID, folder); err != nil {
			return v, err
		}
	}
	if clash > 0 {
		return v, ErrVersionFolder
	}
	fourK := false
	if in.AskLine == "" {
		// A request line's own copy is that line's, never taken for 4K by
		// its label or Pick rules.
		if fourK, err = fourKFor(tx, t.ID, label, in.PickRulesID, in.FourK); err != nil {
			return v, err
		}
	}
	downloaderID, err := checkedVersionDownloader(tx, in.DownloaderID)
	if err != nil {
		return v, err
	}
	category, err := versionCategory(in.Category)
	if err != nil {
		return v, err
	}
	if mediafiles.FolderLookOnly(ctx, tx, in.LibraryFolderID) {
		keep = false // look-only: never searched
	}
	v = mediafiles.Version{TitleID: t.ID, Label: label, PickRulesID: in.PickRulesID, LibraryFolderID: in.LibraryFolderID,
		FolderName: folder, KeepUpToDate: keep, Edition: edition, AudioLanguages: audio, FourK: fourK, AskLine: in.AskLine, NewEpisodes: later, SharedFolder: share, DownloaderID: downloaderID, Category: category}
	if _, err := database.Insert(tx, "versions", &v, by); err != nil {
		return v, err
	}
	items, err := database.Select[mediafiles.Item](ctx, tx, "items", "title_id = ? ORDER BY id", t.ID)
	if err != nil {
		return v, err
	}
	state := mediafiles.SlotNotOutYet
	if GateOpen(t.GateDriver, t.GateOpensAt, now) {
		state = mediafiles.SlotWanted
	}
	reason := gateReason(t.GateDriver, t.GateOpensAt)
	var wait time.Duration
	if t.Kind == "show" {
		defs, err := ReadShowDefaults(ctx, tx)
		if err != nil {
			return v, err
		}
		wait = time.Duration(defs.WaitMinutes) * time.Minute
	}
	for _, it := range items {
		if it.Kind == "episode" {
			// Each episode opens on its own air date, as in the main Version.
			open, r := EpisodeGate(it.AirDate, wait, now)
			state, reason = mediafiles.SlotNotOutYet, r
			if open {
				state = mediafiles.SlotWanted
			}
		}
		sl := &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: state, LastReason: &reason}
		if in.SkipOwned && t.Kind == "show" && it.Kind == "episode" {
			var owned int
			if err := tx.QueryRow(`SELECT count(*) FROM slots s JOIN files f ON f.id = s.file_id
				WHERE s.item_id = ? AND s.version_id != ? AND f.state = 'present'`, it.ID, v.ID).Scan(&owned); err != nil {
				return v, err
			}
			want := owned == 0
			sl.KeepUpToDate = &want
		}
		if _, err := database.Insert(tx, "slots", sl, by); err != nil {
			return v, err
		}
	}
	if in.SkipOwned && t.Kind == "show" && keep {
		// A show that is not kept up to date is never searched, whatever its Versions want.
		if _, err := tx.Exec("UPDATE titles SET keep_up_to_date = 1 WHERE id = ?", t.ID); err != nil {
			return v, err
		}
	}
	return v, nil
}

// AddVersion adds one more wanted copy (for example 4K) to a title that is
// already in the Library. It takes the file lock: the folder name it picks
// must not clash with one a running move or rename is about to use.
func AddVersion(ctx context.Context, s *database.Store, titleID int64, in VersionInput, downloadPaths []string, now time.Time, by domain.Actor) (mediafiles.Version, error) {
	var v mediafiles.Version
	unlock, err := s.LockFilesCtx(ctx)
	if err != nil {
		return v, err
	}
	defer unlock()
	if _, err := CleanLabel(in.Label); err != nil {
		return v, err
	}
	if in.LibraryFolderID != 0 {
		var kind string
		if err := s.Read().QueryRowContext(ctx, "SELECT kind FROM titles WHERE id = ?", titleID).Scan(&kind); errors.Is(err, sql.ErrNoRows) {
			return v, database.ErrNotFound
		} else if err != nil {
			return v, err
		}
		if _, err := CheckVersionFolder(ctx, s.Read(), in.LibraryFolderID, kind, downloadPaths); err != nil {
			return v, err
		}
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var t mediafiles.Title
		if err := database.Get(ctx, tx, "titles", titleID, &t); err != nil {
			return err
		}
		if t.State == "removed" {
			return ErrAlreadyRemoved
		}
		var err error
		v, err = AddVersionTx(ctx, tx, t, in, now, by)
		return err
	})
	return v, err
}

// versionOf reads a Version and checks it belongs to the title.
func versionOf(ctx context.Context, q database.Querier, titleID, versionID int64) (mediafiles.Version, error) {
	var v mediafiles.Version
	if err := database.Get(ctx, q, "versions", versionID, &v); err != nil {
		return v, err
	}
	if v.TitleID != titleID {
		return v, database.ErrNotFound
	}
	return v, nil
}

// EditVersion changes one Version's label, Pick rules or Keep up to date.
// Moving a Version to another Library folder is the move Job's work.
// It changes no folder or file, so it does not wait for the file lock a
// rescan holds.
func EditVersion(ctx context.Context, s *database.Store, titleID, versionID int64, c VersionChange, by domain.Actor) (mediafiles.Version, error) {
	var v mediafiles.Version
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if v, err = versionOf(ctx, tx, titleID, versionID); err != nil {
			return err
		}
		var t mediafiles.Title
		if err := database.Get(ctx, tx, "titles", titleID, &t); err != nil {
			return err
		}
		if t.State == "removed" {
			return ErrAlreadyRemoved
		}
		if c.Label != nil {
			l, err := CleanLabel(*c.Label)
			if err != nil {
				return err
			}
			if taken, err := labelTaken(tx, titleID, v.ID, l); err != nil {
				return err
			} else if taken {
				return ErrVersionLabel
			}
			v.Label = l
		}
		if c.PickRulesID != nil {
			if err := PickRulesFor(tx, c.PickRulesID, t.Kind); err != nil {
				return err
			}
			v.PickRulesID = *c.PickRulesID
		}
		if c.KeepUpToDate != nil {
			if v.KeepUpToDate && !*c.KeepUpToDate {
				if err := dropKeptEpisodes(ctx, tx, v.ID, by); err != nil {
					return err
				}
			}
			v.KeepUpToDate = *c.KeepUpToDate
		}
		if c.DownloaderID != nil {
			v.DownloaderID, err = checkedVersionDownloader(tx, c.DownloaderID)
			if err != nil {
				return err
			}
		}
		if c.Category != nil {
			if v.Category, err = versionCategory(*c.Category); err != nil {
				return err
			}
		}
		if c.NewEpisodes != nil {
			later, err := newEpisodesChoice(*c.NewEpisodes)
			if err != nil {
				return err
			}
			v.NewEpisodes = later
		}
		if c.Edition != nil || c.AudioLanguages != nil {
			edition, audio := v.Edition, v.AudioLanguages
			if c.Edition != nil {
				edition = *c.Edition
			}
			if c.AudioLanguages != nil {
				audio = *c.AudioLanguages
			}
			var err error
			if v.Edition, v.AudioLanguages, err = copyChoices(t.Kind, edition, audio); err != nil {
				return fmt.Errorf("%w: %v", ErrCopyChoice, err)
			}
		}
		if err := database.Update(tx, "versions", &v, by); err != nil {
			return err
		}
		_, err = goodEnoughTx(ctx, tx, v, t.KeepUpToDate, by)
		return err
	})
	return v, err
}

// RemoveVersion drops a Version that is not the main one, holds no file
// that is present or missing (only gone or replaced ones) and has no Slot
// with a download or import under way, nor a finished download still
// waiting to be imported (also one waiting in Needs a decision); its Slots
// go with it.
func RemoveVersion(ctx context.Context, s *database.Store, titleID, versionID int64, by domain.Actor) error {
	return removeVersion(ctx, s, titleID, versionID, false, false, by)
}

// RemoveVersionByHand is RemoveVersion for a person who asked: files that
// are really gone from a readable Library folder no longer hold the Version.
// A main Version with such a file may go when the title has another; the
// oldest one holding a file, else the oldest, becomes main. A main Version
// that never held a file may go when another one holds a file present.
func RemoveVersionByHand(ctx context.Context, s *database.Store, titleID, versionID int64, by domain.Actor) error {
	return removeVersion(ctx, s, titleID, versionID, true, false, by)
}

// RemoveVersionAsked is RemoveVersionByHand that first refuses with a
// HeldFilesError while the Version's deleted files wait in a holding folder:
// once it is gone, Recently deleted can no longer put them back. dropHeld
// is the person's yes to that.
func RemoveVersionAsked(ctx context.Context, s *database.Store, titleID, versionID int64, dropHeld bool, by domain.Actor) error {
	return removeVersion(ctx, s, titleID, versionID, true, !dropHeld, by)
}

// HeldFilesError says how many of a Version's deleted files still wait in
// Recently deleted.
type HeldFilesError struct{ N int }

func (e *HeldFilesError) Error() string {
	return fmt.Sprintf("%d of this Version's files wait in Recently deleted; once it is removed they can no longer be put back", e.N)
}

func removeVersion(ctx context.Context, s *database.Store, titleID, versionID int64, byHand, guardHeld bool, by domain.Actor) error {
	unlock, err := s.LockFilesCtx(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.Write(ctx, func(tx *sql.Tx) error {
		v, err := versionOf(ctx, tx, titleID, versionID)
		if err != nil {
			return err
		}
		var gone []string
		if byHand {
			if gone, err = mediafiles.VersionAllMissingPaths(ctx, tx, v.ID); err != nil {
				return err
			}
		}
		if v.IsMain {
			var others, filled, own int
			if err := tx.QueryRow(`SELECT count(*), coalesce(sum(EXISTS (SELECT 1 FROM files f WHERE f.version_id = v.id AND f.state = 'present')), 0)
				FROM versions v WHERE v.title_id = ? AND v.id != ?`, titleID, v.ID).Scan(&others, &filled); err != nil {
				return err
			}
			if err := tx.QueryRow("SELECT count(*) FROM files WHERE version_id = ?", v.ID).Scan(&own); err != nil {
				return err
			}
			// A main that never held a file gives way to one that holds a file.
			empty := byHand && own == 0 && filled > 0
			if !empty && (len(gone) == 0 || others == 0) {
				return ErrMainVersion
			}
		}
		if err := versionIdle(ctx, tx, v.ID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM files WHERE version_id = ? AND (state = 'present' OR state = 'missing' AND NOT ?)", v.ID, byHand).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrVersionHasFiles
		}
		if guardHeld {
			prefix := importer.HoldingDir + "/"
			if err := tx.QueryRow("SELECT count(*) FROM files WHERE version_id = ? AND state IN ('gone', 'replaced') AND substr(relative_path, 1, ?) = ?", v.ID, len(prefix), prefix).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return &HeldFilesError{N: n}
			}
		}
		if len(gone) > 0 {
			if err := reallyGone(ctx, tx, v.LibraryFolderID, gone); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("DELETE FROM files WHERE version_id = ?", v.ID); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM versions WHERE id = ?", v.ID); err != nil || !v.IsMain {
			return err
		}
		_, err = tx.Exec(`UPDATE versions SET is_main = 1 WHERE id = (SELECT id FROM versions v WHERE title_id = ?
			ORDER BY EXISTS (SELECT 1 FROM files f WHERE f.version_id = v.id AND f.state = 'present') DESC, id LIMIT 1)`, titleID)
		return err
	})
}

// versionIdle refuses a Version with a download or import under way.
func versionIdle(ctx context.Context, q database.Querier, versionID int64) error {
	var busy int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM slots sl WHERE sl.version_id = ? AND (sl.state IN ('chosen', 'downloading', 'stalled', 'importing')
		OR EXISTS (SELECT 1 FROM downloads d, json_each(d.slot_ids) j WHERE j.value = sl.id
			AND (d.state IN ('sent', 'queued', 'downloading', 'stalled', 'paused')
				OR d.state IN ('finished', 'seeding') AND NOT EXISTS (SELECT 1 FROM imports im WHERE im.download_id = d.id AND im.state IN ('done', 'rejected')))))`, versionID).Scan(&busy)
	if err == nil && busy > 0 {
		return ErrVersionBusy
	}
	return err
}

// dropKeptEpisodes ends each episode's own "keep" in a Version being turned
// off, which would otherwise stay wanted in it. "Left out" choices stay.
func dropKeptEpisodes(ctx context.Context, tx *sql.Tx, versionID int64, by domain.Actor) error {
	_, err := tx.ExecContext(ctx, "UPDATE slots SET keep_up_to_date = NULL, updated_at = ?, updated_by = ? WHERE version_id = ? AND keep_up_to_date = 1",
		database.FormatTime(time.Now()), ActorText(by), versionID)
	return err
}

// reallyGone checks on disk that the files recorded as missing are not
// there, in a Library folder that can be read and holds something: an empty
// or unreadable one may be a drive that is not mounted.
func reallyGone(ctx context.Context, q database.Querier, folderID int64, paths []string) error {
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, q, "library_folders", folderID, &lf); err != nil {
		return err
	}
	// One name is enough: a big folder is not listed while the database waits.
	if !holdsSomething(lf.Path) {
		return ErrFolderUnread
	}
	for _, p := range paths {
		switch _, err := os.Stat(filepath.Join(lf.Path, filepath.FromSlash(p))); {
		case err == nil:
			return ErrFileBack
		case !errors.Is(err, fs.ErrNotExist):
			return ErrFolderUnread
		}
	}
	return nil
}

// holdsSomething says whether the folder can be read and has an entry that is
// not HolyArrs's marker file.
func holdsSomething(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	names, _ := f.Readdirnames(8)
	return slices.ContainsFunc(names, func(n string) bool { return !importer.IsMarker(n) })
}

// Clock is the service's time now.
func (s *Service) Clock() time.Time { return s.now() }

// copyChoices validates explicit copy requirements. No choice is inferred for
// an existing Version. Base language codes match inspected stream metadata.
func copyChoices(kind, edition string, audio []string) (string, []string, error) {
	edition = strings.TrimSpace(edition)
	if edition != "" {
		if kind != "movie" {
			return "", nil, errors.New("editions apply to movie copies")
		}
		if _, err := CleanLabel(edition); err != nil || strings.ContainsAny(edition, "{}") {
			return "", nil, errors.New("edition needs a plain label of at most 40 characters")
		}
	}
	if len(audio) > 16 || len(audio) > 0 && kind != "movie" && kind != "show" {
		return "", nil, errors.New("choose up to 16 movie or show audio languages")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, code := range audio {
		code = strings.TrimSpace(code)
		if len(code) < 2 || len(code) > 3 || strings.IndexFunc(code, func(r rune) bool { return r < 'A' || r > 'Z' && r < 'a' || r > 'z' }) >= 0 {
			return "", nil, errors.New("audio languages need base language codes, such as en or ja")
		}
		tag, err := language.Parse(strings.TrimSpace(code))
		base, confidence := tag.Base()
		if err != nil || tag.String() == "und" || base.String() == "und" || confidence == language.No || len(code) > 35 {
			return "", nil, errors.New("audio languages need recognized language codes, such as en or ja")
		}
		code = strings.ToLower(base.String())
		if !seen[code] {
			out = append(out, code)
			seen[code] = true
		}
	}
	return edition, out, nil
}

// CheckAudioLanguages checks audio languages wanted on a movie or show
// before anything is added (the same rules a Version edit uses).
func CheckAudioLanguages(kind string, audio []string) error {
	if _, _, err := copyChoices(kind, "", audio); err != nil {
		return fmt.Errorf("%w: %v", ErrCopyChoice, err)
	}
	return nil
}

// VersionEvent records a change to a title's Versions in History.
func (s *Service) VersionEvent(ctx context.Context, t mediafiles.Title, summary string, v mediafiles.Version, by domain.Actor) {
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventVersionChanged, TitleID: &t.ID, Summary: summary + " of " + t.Name,
		Data:     map[string]any{"version_id": v.ID, "label": v.Label, "pick_rules_id": v.PickRulesID, "library_folder_id": v.LibraryFolderID, "downloader_id": v.DownloaderID, "category": v.Category},
		GroupKey: GroupKey(t.ID)})
}

// fourKFor says whether a new Version of the title is its 4K copy: asked
// for (an error when the title has one), or labelled 4K or on Pick rules
// named 4K while the title has none yet.
func fourKFor(tx *sql.Tx, titleID int64, label string, rulesID int64, want bool) (bool, error) {
	var taken int
	if err := tx.QueryRow(fourKTakenSQL, titleID).Scan(&taken); err != nil {
		return false, err
	}
	if want {
		if taken > 0 {
			return false, ErrFourKTaken
		}
		return true, nil
	}
	if taken > 0 {
		return false, nil
	}
	if strings.EqualFold(label, mediafiles.FourKName) {
		return true, nil
	}
	var named int
	if err := tx.QueryRow(fourKRulesNamedSQL, rulesID, mediafiles.FourKName).Scan(&named); err != nil {
		return false, err
	}
	return named > 0, nil
}

const (
	fourKTakenSQL      = "SELECT count(*) FROM versions WHERE title_id = ? AND four_k = 1"
	fourKRulesNamedSQL = "SELECT count(*) FROM pick_rules WHERE id = ? AND name = ?"
)
