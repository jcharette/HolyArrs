package mediafiles

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// matchShow picks the show among same-named candidates. Show names carry
// no year as a rule, so a single candidate is sure; a year in the name
// tells shows of the same name apart.
func matchShow(p releasename.Result, cands []*TitleRef) Match {
	if p.Year.Value > 0 {
		for _, t := range cands {
			if t.Year == p.Year.Value {
				return Match{Title: t, Conf: releasename.Sure, Detail: fmt.Sprintf("%s (%d) by clean name and year", t.Name, t.Year)}
			}
		}
	}
	if len(cands) == 1 {
		return Match{Title: cands[0], Conf: releasename.Sure, Detail: cands[0].Name + " by clean name"}
	}
	return Match{Conf: releasename.Unknown, Detail: fmt.Sprintf("%d shows are called %q and the name gives no year that tells them apart", len(cands), p.Title.Value)}
}

// yearInName says the year after a show's name is part of one of the
// show's names ("Space: 1999", or another name that ends in a year).
func yearInName(p releasename.Result, t *TitleRef) bool {
	if !p.IsShow() || p.Year.Value == 0 {
		return false
	}
	full := releasename.CleanName(fmt.Sprintf("%s %d", p.Title.Value, p.Year.Value))
	return releasename.SameName(t.Name, full) || slices.ContainsFunc(t.Aliases, func(a string) bool { return releasename.SameName(a, full) })
}

// MatchRelease is MatchTitle for a Release being chosen (search results and
// feeds), as the older apps tie a release to a show: a year right after a
// show's name must be the year the show began, unless the name with that
// year is one of the show's names. Any other year names another show of
// the same name. Files on disk and finished downloads keep MatchTitle,
// which allows any year.
func MatchRelease(p releasename.Result, lib []TitleRef) Match {
	m := MatchTitle(p, lib)
	if t := m.Title; t != nil && p.IsShow() && p.Year.Value > 0 && t.Year > 0 && t.Year != p.Year.Value && !yearInName(p, t) {
		return Match{Conf: releasename.Unknown, Detail: fmt.Sprintf("the name says %d; this show began in %d", p.Year.Value, t.Year)}
	}
	return m
}

// EpisodeRef is one episode of a show as the matcher sees it.
type EpisodeRef struct {
	ItemID   int64
	Season   int
	Episode  int
	Absolute int    // 0: none
	AirDay   string // YYYY-MM-DD, "" when unknown
	// AltSeason and AltEpisode are how release names number the episode
	// when that differs (an anime part TMDB keeps inside one season); 0: none.
	AltSeason  int
	AltEpisode int
	// Name is the episode's name from the details source; "" when unknown.
	// A single-episode Release whose name is exactly another episode's goes
	// to that one (see byName).
	Name string
}

// Label names an episode the way people write it: S01E02.
func (e EpisodeRef) Label() string { return fmt.Sprintf("S%02dE%02d", e.Season, e.Episode) }

// Named is the season and episode release names use for the episode.
func (e EpisodeRef) Named() (int, int) {
	if e.AltSeason > 0 {
		return e.AltSeason, e.AltEpisode
	}
	return e.Season, e.Episode
}

// isPack says the Release holds whole seasons.
func isPack(p releasename.Result) bool {
	switch p.Kind.Value {
	case releasename.KindSeasonPack, releasename.KindMultiSeason, releasename.KindComplete:
		return true
	}
	return false
}

// IsPack says a show Release holds one or more whole seasons.
func IsPack(p releasename.Result) bool { return isPack(p) }

// MatchEpisodes finds the episodes of a show that a Release holds, using
// the show's episode order (aired, daily or absolute). It returns the
// episodes found and, when some numbers name no episode, why.
func MatchEpisodes(p releasename.Result, order string, eps []EpisodeRef) ([]EpisodeRef, string) {
	sh := p.Show
	if sh == nil {
		return nil, "the name gives no episode numbers"
	}
	if sh.Conf == releasename.Guess {
		return nil, strings.Join(p.Notes, "; ") + "; pick the episode by hand"
	}
	var out []EpisodeRef
	find := func(ok func(EpisodeRef) bool) {
		for _, e := range eps {
			if ok(e) {
				out = append(out, e)
			}
		}
	}
	switch p.Kind.Value {
	case releasename.KindSeasonPack, releasename.KindMultiSeason:
		// An episode sits in the season release names give it; the stored
		// season counts only when that finds nothing.
		find(func(e EpisodeRef) bool { s, _ := e.Named(); return slices.Contains(sh.Seasons, s) })
		if len(out) == 0 {
			find(func(e EpisodeRef) bool { return slices.Contains(sh.Seasons, e.Season) })
		}
		if len(out) == 0 {
			return nil, fmt.Sprintf("the show has no episodes in season %s", seasonList(sh.Seasons))
		}
		return out, ""
	case releasename.KindComplete:
		find(func(e EpisodeRef) bool { return e.Season > 0 })
		if len(out) == 0 {
			return nil, "the show has no episodes yet"
		}
		return out, ""
	case releasename.KindDaily:
		return onAirDay(p, eps)
	case releasename.KindAbsolute:
		var missing []string
		for _, n := range sh.Absolute {
			i := slices.IndexFunc(eps, func(e EpisodeRef) bool { return e.Absolute == n })
			if i < 0 {
				missing = append(missing, fmt.Sprint(n))
				continue
			}
			out = append(out, eps[i])
		}
		if len(missing) > 0 {
			return nil, "no episode has the running number " + strings.Join(missing, ", ")
		}
		return out, ""
	}
	// Season and episode numbers (episodes, specials, mini-series parts).
	if len(sh.Seasons) == 0 || len(sh.Episodes) == 0 {
		return nil, "the name gives no episode numbers"
	}
	var missing []string
	for _, n := range sh.Episodes {
		// Release-name numbers first, as the old apps read scene numbers;
		// then the stored ones.
		i := slices.IndexFunc(eps, func(e EpisodeRef) bool { s, x := e.Named(); return s == sh.Seasons[0] && x == n })
		if i < 0 {
			i = slices.IndexFunc(eps, func(e EpisodeRef) bool { return e.Season == sh.Seasons[0] && e.Episode == n })
		}
		if i < 0 {
			missing = append(missing, fmt.Sprintf("S%02dE%02d", sh.Seasons[0], n))
			continue
		}
		out = append(out, eps[i])
	}
	if p.Kind.Value == releasename.KindEpisode && sh.Name != "" {
		var numbered *EpisodeRef
		if len(out) == 1 {
			numbered = &out[0]
		}
		if e, ok := byName(sh.Name, numbered, eps); ok {
			return []EpisodeRef{e}, ""
		}
	}
	if len(missing) > 0 {
		return nil, "the show has no episode " + strings.Join(missing, ", ")
	}
	_ = order // every order keeps season and episode numbers; daily and absolute names are matched above
	return out, ""
}

// EpisodesOn are the episodes that aired on a day, specials included.
func EpisodesOn(day string, eps []EpisodeRef) []EpisodeRef {
	var out []EpisodeRef
	for _, e := range eps {
		if e.AirDay == day {
			out = append(out, e)
		}
	}
	return out
}

// onAirDay is the one episode a daily Release holds. When several aired that
// day, its episode name or part number picks; without either, a
// special gives way to the day's only regular episode, and otherwise the day
// alone cannot tell them apart.
func onAirDay(p releasename.Result, eps []EpisodeRef) ([]EpisodeRef, string) {
	sh := p.Show
	day := EpisodesOn(sh.AirDate, eps)
	if len(day) == 0 {
		return nil, "no episode aired on " + sh.AirDate
	}
	if len(day) == 1 {
		return day, ""
	}
	if e, ok := namedOnDay(p, day); ok {
		return []EpisodeRef{e}, ""
	}
	if regular := regularOf(day); len(regular) == 1 && partsIn(p.Original) == partsIn(p.Title.Value) {
		return regular, ""
	}
	return nil, fmt.Sprintf("%d episodes aired on %s; pick the episode by hand", len(day), sh.AirDate)
}

// namedOnDay is the episode of a day that the words after a daily name's
// date tell: by its episode name, the very same one first ("Reunion Part 2"
// is not "Reunion"), or by "Part 2" and no other word. That is the episode
// whose own name says part 2 (a story may begin on an earlier day), or, when
// no name that day has a part number, the day's second regular episode.
func namedOnDay(p releasename.Result, day []EpisodeRef) (EpisodeRef, bool) {
	name := p.Show.Name
	if partsIn(p.Original) > partsIn(p.Title.Value)+partsIn(name) {
		return EpisodeRef{}, false // "Reunion.Extended.Part.2": the name ends before its part
	}
	form := releasename.FormOf(name)
	if same := slices.DeleteFunc(slices.Clone(day), func(e EpisodeRef) bool { return !form.Same(sourceForm(e.Name)) }); len(same) == 1 {
		return same[0], true
	}
	if e, ok := byName(name, nil, day); ok {
		return e, PartFits(form.Part, e.ItemID, day)
	}
	if form.Part == 0 || form.Base != "" {
		return EpisodeRef{}, false
	}
	regular := regularOf(day)
	if parts := slices.DeleteFunc(slices.Clone(regular), func(e EpisodeRef) bool { return sourceForm(e.Name).Part == 0 }); len(parts) > 0 {
		parts = slices.DeleteFunc(parts, func(e EpisodeRef) bool { return sourceForm(e.Name).Part != form.Part })
		if len(parts) != 1 {
			return EpisodeRef{}, false
		}
		return parts[0], true
	}
	if form.Part > len(regular) {
		return EpisodeRef{}, false
	}
	return regular[form.Part-1], true
}

// PartFits says a name with a part number may be the episode id of a day,
// whose own name gives none: "Reunion Part 2" is "Reunion", unless a later
// regular episode that day has no name yet and may be that part (for part 1,
// an earlier one).
func PartFits(part int, id int64, day []EpisodeRef) bool {
	regular := regularOf(day)
	at := slices.IndexFunc(regular, func(e EpisodeRef) bool { return e.ItemID == id })
	if part == 0 || at < 0 || sourceForm(regular[at].Name).Part > 0 {
		return true
	}
	beside := regular[at+1:]
	if part == 1 {
		beside = regular[:at]
	}
	return !slices.ContainsFunc(beside, func(e EpisodeRef) bool { return sourceForm(e.Name).Plain == "" })
}

var (
	reParts    = regexp.MustCompile(`(?i)\b(?:part|pt)[ ._]*(?:\d{1,2}|[ivx]{1,5}|one|two|three|four|five|six|seven|eight|nine|ten)\b`)
	reChannels = regexp.MustCompile(`\b\d[ .][01]\b`) // "PT.5.1" is a language and its sound
)

// partsIn counts the part numbers in a name ("Part.2", "Pt 1").
func partsIn(name string) int {
	return len(reParts.FindAllString(reChannels.ReplaceAllString(strings.ReplaceAll(name, "_", " "), ""), -1))
}

// regularOf is the episodes that are no specials, in season and episode order.
func regularOf(eps []EpisodeRef) []EpisodeRef {
	var out []EpisodeRef
	for _, e := range eps {
		if e.Season > 0 {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b EpisodeRef) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode))
	})
	return out
}

// NamesOneOfDay says a daily name tells which episode it is of a day that
// has several.
func NamesOneOfDay(p releasename.Result, eps []EpisodeRef) bool {
	if p.Show == nil || p.Kind.Value != releasename.KindDaily {
		return false
	}
	day := EpisodesOn(p.Show.AirDate, eps)
	_, ok := namedOnDay(p, day)
	return ok && len(day) > 1
}

// byName is the episode a single-episode Release's name names when its
// numbers give another, or none: shows that sources number apart ("The
// Office" season 7, where TVDB counts a two-parter twice and TMDB once)
// keep the right episode in the name, not the number (#1599). The name
// must agree with exactly one episode's name, as the file matcher reads
// names (case and punctuation aside; "Classy Christmas Part 2" agrees with
// a "Classy Christmas" kept as one episode, never with "Part 1"), and not
// with the numbered episode's. A name cut short with "..." moves nothing.
// In another season, when the numbers name an episode, it needs the whole name, leading article kept. The numbers win when the
// numbered episode's name is unknown or a stand-in ("TBA"), and when two
// episodes share the name.
func byName(name string, numbered *EpisodeRef, eps []EpisodeRef) (EpisodeRef, bool) {
	f := releasename.FormOf(name)
	if f.Plain == "" || f.Cut {
		return EpisodeRef{}, false
	}
	if numbered != nil {
		own := sourceForm(numbered.Name)
		if own.Plain == "" || f.Agrees(own) {
			return EpisodeRef{}, false
		}
	}
	hit := -1
	for i, e := range eps {
		src := sourceForm(e.Name)
		if !f.Agrees(src) || numbered != nil && e.Season != numbered.Season && f.Whole != src.Whole {
			continue
		}
		if hit >= 0 {
			return EpisodeRef{}, false
		}
		hit = i
	}
	if hit < 0 {
		return EpisodeRef{}, false
	}
	return eps[hit], true
}

// sourceForms keeps each episode name's form once worked out: a search
// sets every Release against the whole episode list, and a long show has
// thousands of names. It holds one entry per distinct name seen.
var sourceForms sync.Map

func sourceForm(name string) releasename.NameForm {
	if f, ok := sourceForms.Load(name); ok {
		return f.(releasename.NameForm)
	}
	f := releasename.SourceForm(name)
	sourceForms.Store(name, f)
	return f
}

// ByName says a single-episode Release was put on episode e by its name
// rather than its numbers (see byName).
func ByName(p releasename.Result, e EpisodeRef) bool {
	sh := p.Show
	if sh == nil || sh.Name == "" || p.Kind.Value != releasename.KindEpisode || len(sh.Seasons) == 0 || len(sh.Episodes) != 1 {
		return false
	}
	s, n := e.Named()
	return !(s == sh.Seasons[0] && n == sh.Episodes[0]) && !(e.Season == sh.Seasons[0] && e.Episode == sh.Episodes[0])
}

// MatchRun is MatchEpisodes for a Release being chosen or imported. A run
// of episodes may end one number past the last one of its season: releases
// often split a finale that the show keeps as one episode. The episodes the
// show has are returned and past names the one left out. A gap inside the
// season, or more than one unknown number, is still refused. Files already
// in a Library folder keep MatchEpisodes, so none is linked by half.
func MatchRun(p releasename.Result, order string, eps []EpisodeRef) (found []EpisodeRef, past, why string) {
	found, why = MatchEpisodes(p, order, eps)
	if why == "" || p.Kind.Value != releasename.KindMultiEpisode || p.Show == nil || len(p.Show.Seasons) == 0 || len(p.Show.Episodes) < 2 {
		return found, "", why
	}
	season, last := p.Show.Seasons[0], len(p.Show.Episodes)-1
	n := p.Show.Episodes[last]
	later := func(e EpisodeRef) bool {
		s, x := e.Named()
		return s == season && x >= n || e.Season == season && e.Episode >= n
	}
	if p.Show.Episodes[last-1] != n-1 || slices.ContainsFunc(eps, later) {
		return nil, "", why
	}
	show := *p.Show
	show.Episodes = show.Episodes[:last]
	p.Show = &show
	if found, w := MatchEpisodes(p, order, eps); w == "" {
		return found, fmt.Sprintf("S%02dE%02d", season, n), ""
	}
	return nil, "", why
}

func seasonList(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = fmt.Sprint(n)
	}
	return strings.Join(parts, ", ")
}

// episodeOrder ranks two show Releases of equal quality, points and
// protocol: a season pack first; then, for anime (running numbers), more
// episodes; for other shows, fewer; then the lower first episode.
func episodeOrder(a, b releasename.Result) (int, string) {
	if !a.IsShow() || !b.IsShow() {
		return 0, ""
	}
	if pa, pb := isPack(a), isPack(b); pa != pb {
		if pa {
			return -1, "on season pack"
		}
		return 1, "on season pack"
	}
	na, nb := episodeCount(a), episodeCount(b)
	if na != nb {
		more := a.Kind.Value == releasename.KindAbsolute || b.Kind.Value == releasename.KindAbsolute
		if (na > nb) == more {
			return -1, "on episodes held"
		}
		return 1, "on episodes held"
	}
	if fa, fb := firstEpisode(a), firstEpisode(b); fa != fb {
		if fa < fb {
			return -1, "on episode number"
		}
		return 1, "on episode number"
	}
	return 0, ""
}

func episodeCount(p releasename.Result) int {
	if p.Show == nil {
		return 0
	}
	return max(len(p.Show.Episodes), len(p.Show.Absolute), 1)
}

func firstEpisode(p releasename.Result) int {
	switch {
	case p.Show == nil:
		return 0
	case len(p.Show.Episodes) > 0:
		return p.Show.Episodes[0]
	case len(p.Show.Absolute) > 0:
		return p.Show.Absolute[0]
	}
	return 0
}

// Gains says whether a Release would be a better copy than a File in
// place under the rules (pick-rules.md section 4); no File in place is
// always a gain. Used per episode for season packs.
func Gains(rel ReleaseFacts, rules PickRulesBody, cur *Current) bool {
	gains, _ := GainsWithPolicy(rel, rules, cur)
	return gains
}

// GainsWithPolicy is Gains that also says whether the gain exists only
// because the release's PolicyUpgrade was applied (the stock check refused).
// A candidate-level PolicyReject is Judge's to handle, not a slot gain.
func GainsWithPolicy(rel ReleaseFacts, rules PickRulesBody, cur *Current) (gains bool, usedPolicy bool) {
	if cur == nil {
		return true, false
	}
	idx := stepIndex(rules, StepFor(rel.Parse))
	if idx < 0 || !rules.Steps[idx].Allowed {
		return false, false
	}
	var v Verdict
	v.better(rel, rules, cur, idx, sumPoints(rel.Parse, rules), 0)
	if v.failed() {
		return false, false
	}
	for _, r := range v.Reasons {
		if r.Code() == "better.policy_upgrade" {
			return true, true
		}
	}
	return true, false
}

// GainsWhy says why a Release does not gain over the current file, for the
// skipped list of a pack or album: "" when it gains. A kept trait is named,
// so a skip the Keep list caused never reads as "a copy as good".
func GainsWhy(rel ReleaseFacts, rules PickRulesBody, cur *Current) string {
	if Gains(rel, rules, cur) {
		return ""
	}
	// Only when Keep is what refused it: a step not allowed or the same
	// release reads as before.
	if idx := stepIndex(rules, StepFor(rel.Parse)); idx >= 0 && rules.Steps[idx].Allowed {
		var v Verdict
		v.better(rel, rules, cur, idx, sumPoints(rel.Parse, rules), 0)
		for _, r := range v.Reasons {
			if r.Rule == "keeps_trait" {
				return "keeps its current file, which " + strings.TrimPrefix(r.Detail, "keep from the current file: ")
			}
		}
	}
	return "already has a copy as good"
}

// taggedShows finds shows whose name, or an alias, matches once a trailing
// country or year mark is left off ("The Office (US)" for "The.Office.S01E01"),
// the way scene names leave the mark out. A release that names a year must
// agree with the show's year, so "Doctor.Who.1963" never takes "Doctor Who (2005)".
// A release naming another country never gets here: "office uk" is not "office".
func taggedShows(p releasename.Result, name string, lib []TitleRef) []*TitleRef {
	var cands []*TitleRef
	for i := range lib {
		t := &lib[i]
		if t.Kind != "show" {
			continue
		}
		for _, n := range append([]string{t.Name}, t.Aliases...) {
			base, _, year, ok := releasename.SplitNameTag(n)
			if !ok || !releasename.SameName(base, name) {
				continue
			}
			if year == 0 {
				year = t.Year
			}
			if p.Year.Value > 0 && year > 0 && year != p.Year.Value {
				continue
			}
			cands = append(cands, t)
			break
		}
	}
	return cands
}

// withTaggedShows adds the second try: shows whose name carries a country
// or year mark. It runs when the plain names found nothing, and also when
// the release names a year none of them has, so a plain-named original
// never takes a release of a year-marked remake.
func withTaggedShows(p releasename.Result, name string, lib []TitleRef, cands []*TitleRef) []*TitleRef {
	if len(cands) == 0 {
		return taggedShows(p, name, lib)
	}
	if p.Year.Value == 0 {
		return cands
	}
	for _, t := range cands {
		if t.Year == p.Year.Value {
			return cands
		}
	}
	var dated []*TitleRef
	for _, t := range taggedShows(p, name, lib) {
		if t.Year == p.Year.Value || tagYear(t, name) == p.Year.Value {
			dated = append(dated, t)
		}
	}
	if len(dated) > 0 {
		return dated
	}
	return cands
}

// tagYear is the year in a show's name mark that fits the base name; 0: none.
func tagYear(t *TitleRef, name string) int {
	for _, n := range append([]string{t.Name}, t.Aliases...) {
		if base, _, year, ok := releasename.SplitNameTag(n); ok && year > 0 && releasename.SameName(base, name) {
			return year
		}
	}
	return 0
}
