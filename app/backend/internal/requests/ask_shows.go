package requests

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediaservers"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// errAskedMeanwhile says someone asked for the same show while this ask was
// being written; asking again joins theirs.
var errAskedMeanwhile = errors.New("asked for at the same moment")

// AskShow asks for a show for p by "tmdb:", "tvdb:", "tvmaze:" or "imdb:"
// id: the whole show when seasons is empty, else the chosen seasons. An
// open ask for the same show joins it (a waiting one takes the new seasons
// too); a show already in the Library is asked only for the seasons it
// neither keeps up to date nor holds on disk yet.
func (s *Service) AskShow(ctx context.Context, p Person, id string, seasons []int) (Result, error) {
	return s.askShowLine(ctx, p, id, seasons, nil, false, false)
}

// AskShowParts asks for whole seasons and single episodes of others (for
// example season 1 whole and episodes 1, 2 and 5 of season 2). Both empty
// is the whole show.
func (s *Service) AskShowParts(ctx context.Context, p Person, id string, seasons []int, eps []domain.AskEpisodes) (Result, error) {
	return s.askShowLine(ctx, p, id, seasons, eps, false, false)
}

// AskShowFutureOnly asks for a show's future seasons only: the seasons and
// episodes that air from now on, not the ones already out.
func (s *Service) AskShowFutureOnly(ctx context.Context, p Person, id string) (Result, error) {
	return s.askShowLine(ctx, p, id, nil, nil, true, false)
}

// AskShowFourK asks for a 4K copy of a show, with the same choices as a
// plain ask (seasons, single episodes, or future seasons only). It is its
// own ask, approved apart from a plain one, and joins only other 4K asks.
func (s *Service) AskShowFourK(ctx context.Context, p Person, id string, seasons []int, eps []domain.AskEpisodes, futureOnly bool) (Result, error) {
	return s.askShowLine(ctx, p, id, seasons, eps, futureOnly, true)
}

// AskShowQuality asks for a show in one line of what people can ask for
// (empty: p's first line), with the same choices as AskShowFourK. A line p
// may not use is ErrQualityNotOffered.
func (s *Service) AskShowQuality(ctx context.Context, p Person, id string, seasons []int, eps []domain.AskEpisodes, futureOnly bool, quality string) (Result, error) {
	l, err := pickQuality(ctx, s.Store.Read(), p, "show", quality)
	if err != nil {
		return Result{}, err
	}
	return s.askShow(ctx, p, strings.TrimSpace(id), seasons, eps, futureOnly, l, false)
}

// askShowLine asks on the Standard line, or the 4K line for fourK.
func (s *Service) askShowLine(ctx context.Context, p Person, id string, seasons []int, eps []domain.AskEpisodes, futureOnly, fourK bool) (Result, error) {
	l, err := builtInLine(ctx, s.Store.Read(), "show", fourK)
	if err != nil {
		return Result{}, err
	}
	return s.askShow(ctx, p, strings.TrimSpace(id), seasons, eps, futureOnly, l, false)
}

// fits says whether an open ask o gives what a new ask wants: its seasons
// cover them, and a future-only ask only fits another future-only ask.
func fits(o domain.Ask, want []int, wantEps []domain.AskEpisodes, futureOnly bool) bool {
	if futureOnly || o.FutureOnly {
		return o.FutureOnly && futureOnly || (futureOnly && wholeShow(o))
	}
	return coversParts(o, want, wantEps)
}

func (s *Service) askShow(ctx context.Context, p Person, id string, seasons []int, asked []domain.AskEpisodes, futureOnly bool, q QualityLine, retried bool) (Result, error) {
	if err := partHidden(p, "show"); err != nil {
		return Result{}, err
	}
	db := s.Store.Read()
	fourK := q.ID == QualityFourK
	if fourK && p.NoFourK {
		return Result{}, ErrQualityNotOffered
	}
	defs, err := library.ReadShowDefaults(ctx, db)
	if err != nil {
		return Result{}, err
	}
	sh, err := shows.New(s.Library).LookupShow(ctx, id, defs.Source)
	if err != nil {
		return Result{}, err
	}
	if p.MaxRating != "" {
		tid, err := library.ShowByIDs(ctx, db, sh.IDs)
		if err != nil {
			return Result{}, err
		}
		if err := libraryOverLimit(ctx, db, p, "show", tid); err != nil {
			return Result{}, err
		}
		if err := overLimit(p, "show", sh.Rating); err != nil {
			return Result{}, err
		}
	}
	want, err := pickSeasons(seasons, sh.Seasons)
	if err != nil {
		return Result{}, err
	}
	eps, err := pickEpisodes(asked, want, sh.Seasons)
	if err != nil {
		return Result{}, err
	}
	if futureOnly {
		want, eps = []int{}, []domain.AskEpisodes{}
	}
	title := domain.Ask{Kind: "show", Ref: id, SourceIDs: sh.IDs}
	if !p.switched {
		if q, err = s.animeLine(ctx, title, q); err != nil {
			return Result{}, err
		}
	}
	fourK = q.ID == QualityFourK
	tid, err := library.ShowByIDs(ctx, db, sh.IDs)
	if err != nil {
		return Result{}, err
	}
	// The Library holds the ask's own copy (the 4K one for a 4K ask, else
	// a plain one); without it everything asked is still to get.
	var vid int64
	if tid != 0 {
		if vid, err = askCopy(ctx, db, tid, "show", q.ID, q.Extra); err != nil {
			return Result{}, err
		}
	}
	// What the Library lacks of what was asked: only that joins or widens an
	// open ask or makes a new one, so a second person's ask does not widen
	// one back to seasons on disk (a waiting future-only ask still becomes
	// the whole show when the Library lacks something asked for).
	narrowed := vid != 0 && !futureOnly
	missing, missingEps := want, eps
	var copies []int64
	if narrowed {
		if copies, err = s.showCopies(ctx, db, p, tid, vid, q, domain.Ask{Kind: "show", Ref: id, SourceIDs: sh.IDs}); err != nil {
			return Result{}, err
		}
		for i, c := range copies {
			m := []int{}
			if len(want) > 0 || len(eps) == 0 {
				if m, err = notKept(ctx, db, tid, c, want, s.now()); err != nil {
					return Result{}, err
				}
			}
			e, err := episodesNotKept(ctx, db, tid, c, eps, s.now())
			if err != nil {
				return Result{}, err
			}
			if i == 0 {
				missing, missingEps = m, e
			} else {
				missing, missingEps = widen(missing, m), unionEpisodes(missingEps, e)
			}
		}
	}
	held := narrowed && len(missing) == 0 && len(missingEps) == 0
	open, err := openShowAsks(ctx, db, sh.IDs, q)
	if err != nil {
		return Result{}, err
	}
	for _, o := range open {
		if fits(o, want, eps, futureOnly) || fits(o, missing, missingEps, futureOnly) {
			return s.join(ctx, p, o.ID)
		}
	}
	for _, o := range open {
		if o.State == domain.AskAsked && !futureOnly && !held {
			res, err := s.joinWider(ctx, p, o, missing, missingEps)
			if errors.Is(err, ErrNotOpen) && !retried {
				// Decided between the look and the write: look again.
				return s.askShow(ctx, p, id, seasons, asked, futureOnly, q, true)
			}
			return res, err
		}
	}
	if held {
		// A 4K request only where a 4K copy can come (copies lists it).
		if p4, l, ok := s.fourKInstead(ctx, p, tid, title, q); ok && len(copies) > 1 {
			return s.askShow(ctx, p4, id, seasons, asked, futureOnly, l, retried)
		}
		ready, err := showReady(ctx, db, tid, vid, want, eps, s.now())
		if err == nil && !ready {
			// showReady counts only aired episodes, so a season held by
			// files with no air date needs this second look.
			ready, err = holdsAll(ctx, db, tid, vid, want, eps, s.now())
		}
		if err != nil {
			return Result{}, err
		}
		return Result{}, &InLibraryError{TitleID: tid, Ready: ready, Show: true}
	}
	want, eps = missing, missingEps
	if vid != 0 && futureOnly {
		var keep bool
		var policy string
		var choice sql.NullString
		if err := db.QueryRowContext(ctx, askShowSQL, tid).Scan(&keep, &policy, &choice); err != nil {
			return Result{}, err
		}
		if keep && policy == "all" && (choice.String == library.SeasonsFuture || choice.String == library.SeasonsAll) {
			if p4, l, ok := s.fourKInstead(ctx, p, tid, title, q); ok {
				return s.askShow(ctx, p4, id, seasons, asked, futureOnly, l, retried)
			}
			return Result{}, &InLibraryError{TitleID: tid, Show: true}
		}
	} else if vid == 0 && !q.Extra && !futureOnly && len(want) == 0 && len(eps) == 0 {
		// The whole show, held in a library counted as owned. Picked
		// seasons still go through: the server may lack them.
		if on, err := mediaservers.OwnedOn(ctx, db, "show", sh.IDs); err != nil {
			return Result{}, err
		} else if len(on) > 0 {
			if p4, l, ok := s.fourKInstead(ctx, p, tid, title, q); ok {
				return s.askShow(ctx, p4, id, seasons, asked, futureOnly, l, retried)
			}
			return Result{}, &InLibraryError{TitleID: tid, Ready: true, Show: true, Server: on[0]}
		}
	}
	if never, err := library.ShowOnNeverAdd(ctx, db, sh.IDs); err != nil {
		return Result{}, err
	} else if never {
		return Result{}, shows.ErrShowNeverAdd
	}
	if err := s.checkLimit(ctx, db, p, KindShows); err != nil {
		return Result{}, err
	}
	now := s.now()
	ids := map[string]string{}
	for k, v := range sh.IDs {
		if v != "" {
			ids[k] = v
		}
	}
	a := domain.Ask{Kind: "show", TMDBID: ids["tmdb"], Ref: id, SourceIDs: ids, Seasons: want, Episodes: eps, FutureOnly: futureOnly, Name: sh.Name, Poster: sh.Poster,
		State: domain.AskAsked, AskedBy: p.UserID, AskedAt: now}
	withQuality(&a, q)
	if sh.Year > 0 {
		y := sh.Year
		a.Year = &y
	}
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		// Look again inside the write, so two people asking at once end
		// up on one ask, and asks sent at once cannot all pass the limit.
		// Only an open ask this one would join or widen counts; an
		// approved ask for other seasons does not stop a new ask.
		open, err := openShowAsks(ctx, tx, ids, q)
		if err != nil {
			return err
		}
		for _, o := range open {
			if fits(o, want, eps, futureOnly) || (o.State == domain.AskAsked && !futureOnly) {
				return errAskedMeanwhile
			}
		}
		if err := s.checkLimit(ctx, tx, p, KindShows); err != nil {
			return err
		}
		if _, err := database.Insert(tx, "asks", viaPlugin(ctx, withFolder(ctx, &a)), p.actor()); err != nil {
			return err
		}
		_, err = tx.Exec(askShowSQL2, a.ID, p.UserID, database.FormatTime(now))
		return err
	})
	if errors.Is(err, errAskedMeanwhile) && !retried {
		return s.askShow(ctx, p, id, seasons, asked, futureOnly, q, true)
	}
	if err != nil {
		return Result{}, err
	}
	s.event(ctx, &domain.Event{Actor: p.actor(), Kind: domain.EventAskMade, Summary: p.Name + " asked for " + label(a),
		Data: map[string]any{"ask_id": a.ID, "show": id, "seasons": askSeasonWords(a), "asked_by": p.Name, "asked_by_ids": []int64{p.UserID}}, GroupKey: groupKey(a.ID)})
	if s.autoApproves(ctx, p, true, fourK) {
		if got, _, err := s.decide(ctx, a.ID, p, ApproveOptions{}, true); err == nil {
			return Result{Ask: got}, nil
		} else {
			log.Printf("asks: auto-approve %s: %v", a.Name, err)
		}
	}
	s.tellStaff(ctx, a, p, sh.Overview)
	s.changed(ctx, a.ID)
	return Result{Ask: a}, nil
}

// ErrNoSuchSeason says an asked-for season is not in the show.
var ErrNoSuchSeason = errors.New("the show has no such season")

// pickSeasons checks the asked-for seasons against the show's and sorts
// them; empty stays empty (the whole show).
func pickSeasons(asked []int, known []metadata.Season) ([]int, error) {
	out := []int{}
	for _, n := range asked {
		if !slices.ContainsFunc(known, func(k metadata.Season) bool { return k.Number == n }) {
			return nil, ErrNoSuchSeason
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// covers says whether an ask for have already asks for want.
func covers(have, want []int) bool {
	if len(have) == 0 {
		return true
	}
	if len(want) == 0 {
		return false
	}
	for _, n := range want {
		if !slices.Contains(have, n) {
			return false
		}
	}
	return true
}

// widen joins two season lists. An empty one adds nothing here: it is the
// whole show only on an ask with no episodes, which widenParts checks.
func widen(a, b []int) []int {
	out := append([]int{}, a...)
	for _, n := range b {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// openShowAsks finds the open asks (waiting or approved) for the copy one
// line of what people can ask for stands for (the lines on the main copy
// share it), for a show with any of ids, oldest first.
func openShowAsks(ctx context.Context, q database.Lister, ids map[string]string, line QualityLine) ([]domain.Ask, error) {
	var or []string
	args := []any{line.ID, line.Extra}
	for _, k := range []string{"tmdb", "tvdb", "tvmaze", "imdb"} {
		if ids[k] != "" {
			or = append(or, "json_extract(source_ids, '$."+k+"') = ?")
			args = append(args, ids[k])
		}
	}
	if len(or) == 0 {
		return nil, nil
	}
	return database.Select[domain.Ask](ctx, q, "asks", "kind = 'show' AND (quality = ? OR (? = 0 AND quality_extra = 0)) AND state IN ('asked', 'approved') AND ("+strings.Join(or, " OR ")+") ORDER BY id", args...)
}

// joinWider adds p to a waiting show ask that asks for fewer seasons, and
// widens it to the seasons p asked for too. Asking for more seasons is a
// new ask for p: it counts as one against p's show limit, checked inside
// the write before anything changes.
func (s *Service) joinWider(ctx context.Context, p Person, o domain.Ask, want []int, wantEps []domain.AskEpisodes) (Result, error) {
	return s.joinWiderWith(ctx, p, o, KindShows, func(a *domain.Ask) { widenParts(a, want, wantEps); a.FutureOnly = false },
		func(a domain.Ask) map[string]any { return map[string]any{"seasons": askSeasonWords(a)} })
}

// joinWiderWith adds p to a waiting ask and grows it; it counts as one ask
// against p's limit for kind, and data adds to the Event.
func (s *Service) joinWiderWith(ctx context.Context, p Person, o domain.Ask, kind string, grow func(*domain.Ask), data func(domain.Ask) map[string]any) (Result, error) {
	var cur domain.Ask
	already := false
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if cur, err = get(ctx, tx, o.ID); err != nil {
			return err
		}
		if cur.State != domain.AskAsked {
			return ErrNotOpen
		}
		var n int
		if err := tx.QueryRow(joinWiderWithSQL, o.ID, p.UserID).Scan(&n); err != nil {
			return err
		}
		already = n > 0
		if !already {
			if err := s.checkLimit(ctx, tx, p, kind); err != nil {
				return err
			}
		}
		grow(&cur)
		withFolder(ctx, &cur)
		if err := database.Update(tx, "asks", &cur, p.actor()); err != nil {
			return err
		}
		if already {
			return nil
		}
		_, err = tx.Exec(joinWiderWithSQL2, o.ID, p.UserID, database.FormatTime(s.now()))
		return err
	})
	if err != nil {
		return Result{}, err
	}
	if already {
		s.changed(ctx, cur.ID)
		return Result{Ask: cur, Already: true}, nil
	}
	d := map[string]any{"ask_id": cur.ID, "asked_by": p.Name, "asked_by_ids": []int64{p.UserID}}
	for k, v := range data(cur) {
		d[k] = v
	}
	s.event(ctx, &domain.Event{Actor: p.actor(), Kind: domain.EventAskJoined, TitleID: cur.TitleID, Summary: p.Name + " also asked for " + label(cur),
		Data: d, GroupKey: groupKey(cur.ID)})
	if s.autoApproves(ctx, p, true, cur.FourK) {
		if got, _, err := s.decide(ctx, cur.ID, p, ApproveOptions{}, true); err == nil {
			cur = got
		}
	}
	s.changed(ctx, cur.ID)
	return Result{Ask: cur, Joined: true}, nil
}

// regularSeasons lists a show's seasons in the Library except specials.
func regularSeasons(ctx context.Context, db querier, titleID int64) ([]int, error) {
	rows, err := db.QueryContext(ctx, regularSeasonsSQL, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int{}
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// notKept lists which of the wanted seasons (empty: the whole show, every
// season but specials) a show in the Library does not keep up to date or
// hold on disk yet. A season held already has a file in the ask's copy
// (versionID; 0 counts no file) for every aired episode, whatever Keep up
// to date says (see onDiskCount.held): a show added from disk follows
// only new episodes at first. In a look-only folder, where nothing is ever
// fetched, a whole-show ask also leaves out seasons with nothing aired
// once a season is on disk; elsewhere they are asked for, so approving
// brings them when they air.
func notKept(ctx context.Context, db querier, titleID, versionID int64, want []int, now time.Time) ([]int, error) {
	whole := len(want) == 0
	if whole {
		var err error
		if want, err = regularSeasons(ctx, db, titleID); err != nil {
			return nil, err
		}
	}
	var showKeep bool
	if err := db.QueryRowContext(ctx, notKeptSQL, titleID).Scan(&showKeep); err != nil {
		return nil, err
	}
	out, notOut, onDiskSeasons := []int{}, []int{}, 0
	for _, n := range want {
		var keep bool
		err := db.QueryRowContext(ctx, notKeptSQL2, titleID, n).Scan(&keep)
		if errors.Is(err, sql.ErrNoRows) {
			// A season the Library does not know yet (the next refresh adds
			// it) is asked for.
			out = append(out, n)
			continue
		}
		if err != nil {
			return nil, err
		}
		if showKeep && keep {
			continue
		}
		c, err := onDisk(ctx, db, ownedSeasonSQL, versionID, now, titleID, n)
		switch {
		case err != nil:
			return nil, err
		case c.held():
			onDiskSeasons++
		case whole && c.notOut():
			notOut = append(notOut, n)
		default:
			out = append(out, n)
		}
	}
	if len(notOut) == 0 {
		return out, nil
	}
	if onDiskSeasons > 0 && mediafiles.VersionLookOnly(ctx, db, versionID) {
		return out, nil
	}
	return widen(out, notOut), nil
}

// onDiskCount is what ownedSeasonSQL or ownedEpisodeSQL counts: episodes
// with a file, aired ones with and without one, and ones with no air date
// without and with one.
type onDiskCount struct{ in, airedIn, missing, undatedMissing, undatedIn int }

// held: no aired episode lacks a file, and an aired one has one. With none
// aired, the episodes with no air date have them all.
func (c onDiskCount) held() bool {
	return c.missing == 0 && (c.airedIn > 0 || c.undatedIn > 0 && c.undatedMissing == 0)
}

// notOut: nothing has aired, and no episode with no air date has a file. A
// file of an episode that airs later does not count.
func (c onDiskCount) notOut() bool {
	return c.missing == 0 && c.airedIn == 0 && c.undatedIn == 0
}

// onDisk reads ownedSeasonSQL or ownedEpisodeSQL for the Version versionID
// (0: no copy, so no files).
func onDisk(ctx context.Context, db querier, q string, versionID int64, now time.Time, where ...any) (onDiskCount, error) {
	var c onDiskCount
	at := database.FormatTime(now)
	err := db.QueryRowContext(ctx, q, append([]any{at, at, versionID}, where...)...).Scan(&c.in, &c.airedIn, &c.missing, &c.undatedMissing, &c.undatedIn)
	return c, err
}

// holdsEpisode says whether the Version versionID has a file for an
// episode of a show, whenever it airs.
func holdsEpisode(ctx context.Context, db querier, versionID int64, now time.Time, titleID int64, season, episode int) (bool, error) {
	c, err := onDisk(ctx, db, ownedEpisodeSQL, versionID, now, titleID, season, episode)
	return c.in > 0, err
}

// holdsAll says whether the Version versionID holds every season and
// episode asked for. For the whole show (both empty) a season with nothing
// out or on disk yet is passed over, so long as one season is held.
func holdsAll(ctx context.Context, db querier, titleID, versionID int64, seasons []int, eps []domain.AskEpisodes, now time.Time) (bool, error) {
	whole := len(seasons) == 0 && len(eps) == 0
	if whole {
		var err error
		if seasons, err = regularSeasons(ctx, db, titleID); err != nil {
			return false, err
		}
	}
	held := 0
	for _, n := range seasons {
		c, err := onDisk(ctx, db, ownedSeasonSQL, versionID, now, titleID, n)
		switch {
		case err != nil:
			return false, err
		case c.held():
			held++
		case whole && c.notOut():
			// Nothing of it is out or on disk yet.
		default:
			return false, nil
		}
	}
	for _, e := range eps {
		for _, n := range e.Episodes {
			if ok, err := holdsEpisode(ctx, db, versionID, now, titleID, e.Season, n); err != nil || !ok {
				return false, err
			}
			held++
		}
	}
	return held > 0, nil
}

// showReady says whether every aired episode of the seasons (empty: every
// season but specials) has a file in the Version versionID (the ask's own
// copy), with at least one aired. No such copy is not ready.
func showReady(ctx context.Context, db querier, titleID, versionID int64, seasons []int, eps []domain.AskEpisodes, now time.Time) (bool, error) {
	if versionID == 0 {
		return false, nil
	}
	if len(seasons) == 0 && len(eps) == 0 {
		var err error
		if seasons, err = regularSeasons(ctx, db, titleID); err != nil {
			return false, err
		}
	}
	if len(seasons) == 0 && len(eps) == 0 {
		return false, nil
	}
	args := []any{versionID, titleID}
	var or []string
	if len(seasons) > 0 {
		or = append(or, "p.number IN ("+strings.TrimSuffix(strings.Repeat("?,", len(seasons)), ",")+")")
		for _, n := range seasons {
			args = append(args, n)
		}
	}
	for _, e := range eps {
		or = append(or, "(p.number = ? AND json_extract(i.numbers, '$.episode') IN ("+strings.TrimSuffix(strings.Repeat("?,", len(e.Episodes)), ",")+"))")
		args = append(args, e.Season)
		for _, n := range e.Episodes {
			args = append(args, n)
		}
	}
	args = append(args, database.FormatTime(now))
	var aired, ready int
	err := db.QueryRowContext(ctx, showReadySQL+strings.Join(or, " OR ")+`) AND i.air_date IS NOT NULL AND i.air_date <= ?`,
		args...).Scan(&aired, &ready)
	return aired > 0 && aired == ready, err
}

// addShowForAsk adds the asked-for show (or finds it in the Library) and
// keeps the asked-for seasons up to date. Only the asked copy is added: a
// new show asked for in 4K gets its main copy as the 4K copy, as a movie
// does. It says true when the approver's pick was not used because that
// copy was there.
func (s *Service) addShowForAsk(ctx context.Context, a domain.Ask, set Settings, opt ApproveOptions, by Person) (int64, bool, error) {
	tid, err := library.ShowByIDs(ctx, s.Store.Read(), a.SourceIDs)
	if err != nil {
		return 0, false, err
	}
	mine, personal := s.personPlace(ctx, a, set)
	if personal {
		set = mine
	}
	set, anime, err := s.animePlace(ctx, a, set, opt, tid != 0, personal)
	if err != nil {
		return 0, false, err
	}
	// A folder chosen for this ask (the person's own, anime, the request
	// rules') stands before the one on its Pick rules.
	chosenFolder := set.ShowLibraryFolderID
	if set, err = s.withAddDefaults(ctx, a, set); err != nil {
		return 0, false, err
	}
	if err := askedRules(ctx, s.Store.Read(), a, &opt, set.ShowFourKLibraryFolderID, set.ShowFourKPickRulesID, set.ShowLibraryFolderID); err != nil {
		return 0, false, err
	}
	if err := linePlace(ctx, s.Store.Read(), a, set, &opt); err != nil {
		return 0, false, err
	}
	if !a.FourK && opt.LibraryFolderID == 0 && chosenFolder == 0 {
		opt.LibraryFolderID = library.RulesFolder(ctx, s.Store.Read(), cmp.Or(opt.PickRulesID, set.ShowPickRulesID), "show")
	}
	kept := false
	if tid != 0 {
		// In the Library: the ask's own copy (4K, or plain beside a 4K-only
		// show) is added in one write; the main copy stays as it is.
		if kept, err = s.addCopy(ctx, tid, a, opt, set.ShowLibraryFolderID, set.ShowPickRulesID, by); err != nil {
			return 0, false, err
		}
	}
	if tid == 0 {
		o := shows.ShowAddOptions{LibraryFolderID: opt.LibraryFolderID, PickRulesID: opt.PickRulesID, Seasons: "all", WhyAdded: "ask", MainFourK: a.FourK}
		if line := ownTarget(a); line != "" {
			o.MainLine, o.MainLabel = line, a.QualityName
		}
		if !wholeShow(a) {
			o.Seasons = "none"
		}
		if a.FutureOnly {
			o.Seasons = library.SeasonsFuture
		}
		if o.LibraryFolderID == 0 {
			o.LibraryFolderID = set.ShowLibraryFolderID
		}
		if o.PickRulesID == 0 {
			o.PickRulesID = set.ShowPickRulesID
		}
		copies, err := s.askCopies(ctx, "show", set, anime)
		if err != nil {
			return 0, false, err
		}
		o.Copies = &copies
		var dup *shows.ShowAlreadyAddedError
		tid, _, err = shows.New(s.Library).AddShow(ctx, a.Ref, o, by.actor())
		switch {
		case errors.As(err, &dup):
			tid = dup.TitleID
			if kept, err = s.addCopy(ctx, tid, a, opt, set.ShowLibraryFolderID, set.ShowPickRulesID, by); err != nil {
				return 0, false, err
			}
		case err != nil:
			return 0, false, err
		case wholeShow(a):
			return tid, kept, nil
		}
	}
	if a.FutureOnly {
		return tid, kept, shows.New(s.Library).KeepFuture(ctx, tid, by.actor())
	}
	db := s.Store.Read()
	var showKeep bool
	if err := db.QueryRowContext(ctx, addShowForAskSQL, tid).Scan(&showKeep); err != nil {
		return 0, false, err
	}
	if !showKeep {
		on := true
		if _, err := s.Library.Edit(ctx, tid, library.TitleChange{KeepUpToDate: &on}, false, by.actor()); err != nil {
			return 0, false, err
		}
	}
	seasons := a.Seasons
	if wholeShow(a) {
		if seasons, err = regularSeasons(ctx, db, tid); err != nil {
			return 0, false, err
		}
	}
	for _, n := range seasons {
		var keep bool
		err := db.QueryRowContext(ctx, addShowForAskSQL2, tid, n).Scan(&keep)
		if errors.Is(err, sql.ErrNoRows) || keep {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if err := shows.New(s.Library).SetSeason(ctx, tid, n, true, by.actor()); err != nil && !errors.Is(err, library.ErrNoSuchSeason) {
			return 0, false, err
		}
	}
	for _, e := range a.Episodes {
		if err := shows.New(s.Library).KeepEpisodes(ctx, tid, e.Season, e.Episodes, by.actor()); err != nil && !errors.Is(err, library.ErrNoSuchSeason) {
			return 0, false, err
		}
	}
	return tid, kept, nil
}

// readyShows finds approved show asks whose asked-for seasons are all in
// the Library (every aired episode has a file).
func (s *Service) readyShows(ctx context.Context) ([]domain.Ask, error) {
	as, err := database.Select[domain.Ask](ctx, s.Store.Read(), "asks", readyShowsSQL)
	if err != nil {
		return nil, err
	}
	if len(as) == 0 {
		return nil, nil
	}
	var out []domain.Ask
	own, err := ownCopyLines(ctx, s.Store.Read(), "show")
	if err != nil {
		return nil, err
	}
	for _, a := range as {
		vid, err := copyFor(ctx, s.Store.Read(), *a.TitleID, askTarget(a), own)
		if err != nil {
			return nil, err
		}
		ok, err := showReady(ctx, s.Store.Read(), *a.TitleID, vid, a.Seasons, a.Episodes, s.now())
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, a)
		}
	}
	return out, nil
}

// seasonWords says which seasons an ask is for: "the whole show",
// "season 2" or "seasons 1, 2 and 4".
func seasonWords(seasons []int) string {
	switch len(seasons) {
	case 0:
		return "the whole show"
	case 1:
		return "season " + strconv.Itoa(seasons[0])
	}
	parts := make([]string, len(seasons))
	for i, n := range seasons {
		parts[i] = strconv.Itoa(n)
	}
	return fmt.Sprintf("seasons %s and %s", strings.Join(parts[:len(parts)-1], ", "), parts[len(parts)-1])
}

// askSeasonWords says which seasons a show ask is for, "future seasons
// only" for a future-only ask.
func askSeasonWords(a domain.Ask) string {
	if a.FutureOnly {
		return "future seasons only"
	}
	if len(a.Episodes) > 0 {
		return partsWords(a.Seasons, a.Episodes)
	}
	return seasonWords(a.Seasons)
}
