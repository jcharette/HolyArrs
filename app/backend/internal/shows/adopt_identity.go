package shows

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A file in a show folder is tied to its episodes by the numbers in its
// name, then checked against the episode name Sonarr (and HolyArrs) write
// after them: "Show - S01E21 - 022 - Advance of the Fool [Bluray-1080p]".
// Two details sources can number one episode differently (specials, a
// double episode kept as one, a running number that counts a special), so
// numbers that fit an episode are not enough when the name in the file
// says it is another one.

// How a file's episodes were found; AdoptEpisodeFile.Check carries it.
const (
	// checkAgree: the episode name in the file name, or with no name its
	// running number, agrees with the episodes its numbers give (see
	// nameForm.agrees and episodeIndex.close for how names agree).
	checkAgree = "agree"
	// checkNumber: by the numbers alone, as the file name, or on TheTVDB
	// the episode, gives no name to check.
	checkNumber = "number"
	// checkByName: the numbers give another episode, or none, and the
	// episode name is exactly that of one episode: the name placed the file.
	checkByName = "by_name"
	// checkDisagree: the numbers and the episode name, or the running
	// number beside them, do not fit together. The file is left alone,
	// except on TheTVDB, whose numbers Sonarr named it by, when its name, or
	// its running number, is no episode's: the numbers then stand, unless
	// more files of that season disagree than agree.
	checkDisagree = "disagree"
)

var (
	// reEpisodeToken is the episode part of one " - " piece of a file
	// name: S01E02, S01E01-E02, S01E01E02, S01E01-02, 1x02 or an air day.
	reEpisodeToken = regexp.MustCompile(`(?i)(?:^|[ ._])(?:s\d{1,4}(?:[ ._-]?e\d{1,4})+(?:[ ._-]*(?:s\d{1,4})?[ ._-]?e\d{1,4}|-\d{1,4})*|\d{1,2}x\d{1,4}(?:[-x]\d{1,4})*|\d{4}[-. ]\d{2}[-. ]\d{2})$`)
	// reRunningPiece is a piece that is only a running number or a range
	// of them ("022", "001-002").
	reRunningPiece = regexp.MustCompile(`^(\d{1,4})(?:-(\d{1,4}))?$`)
	// reTitleTags is where the release details start after an episode
	// name: a bracket, a parenthesis holding a resolution, source or codec,
	// or a quality written plainly ("Bluray-1080p", "1080p WEB", "SDTV").
	// With no name before it (Sonarr leaves an empty name out), it is all
	// there is.
	reTitleTags = regexp.MustCompile(`(?i)(?:\s*[\[{]|\s*\([^)]*\b(?:\d{3,4}p|4k|uhd|web|web-?dl|webrip|blu-?ray|bdrip|remux|hdtv|x26[45]|h\.?26[45]|hevc|avc)\b|(?:^|\s+)\d{3,4}p\b|(?:^|\s+)(?:hdtv|webdl|web-dl|webrip|bluray)-\d{3,4}p\b|(?:^|\s+)(?:sdtv|dvd|dvd-r|raw-hd|unknown)(?:\s+(?:proper|real|v\d))*\s*$).*$`)
)

// sonarrParts reads the running number and the episode name from a file
// name (no extension) laid out as Sonarr and HolyArrs name files:
// "<show> - <episode> - [<running number> - ]<name> <details>", or
// "<show> - <running number> - <name>". Scene names ("Show.S01E02.1080p")
// give neither: the words after their numbers are no name to trust.
func sonarrParts(base string) ([]int, string) {
	segs := strings.Split(base, " - ")
	token := func(s string) bool { return reEpisodeToken.MatchString(strings.TrimSpace(s)) }
	var abs []int
	i := slices.IndexFunc(segs, token)
	if i >= 0 {
		for i+1 < len(segs) && token(segs[i+1]) {
			i++
		}
		if i+1 < len(segs) {
			if a := runningPiece(segs[i+1]); a != nil {
				abs, i = a, i+1
			}
		}
	} else {
		for j := 1; j < len(segs) && i < 0; j++ {
			if a := runningPiece(segs[j]); a != nil {
				abs, i = a, j
			}
		}
		if i < 0 {
			return nil, ""
		}
	}
	rest := strings.Join(segs[i+1:], " - ")
	if loc := reTitleTags.FindStringIndex(rest); loc != nil {
		rest = rest[:loc[0]]
	}
	rest = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest), "-"))
	return abs, rest
}

// fileTitle is the episode name a file name gives, "" when none.
func fileTitle(base string) string {
	_, t := sonarrParts(base)
	return t
}

// fileAbsolute is the running number a file name gives beside its season
// and episode ("S01E21 - 022"), or as its only number; nil when none.
func fileAbsolute(base string) []int {
	a, _ := sonarrParts(base)
	return a
}

func runningPiece(s string) []int {
	m := reRunningPiece.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil
	}
	a, _ := strconv.Atoi(m[1])
	b := a
	if m[2] != "" {
		b, _ = strconv.Atoi(m[2])
	}
	if a < 1 || b < a || b-a > 50 {
		return nil
	}
	out := []int{}
	for n := a; n <= b; n++ {
		out = append(out, n)
	}
	return out
}

// episodeIndex is a show's episode list as the file matcher reads it.
type episodeIndex struct {
	eps   []metadata.Episode
	refs  []mediafiles.EpisodeRef // ItemID is the place in eps plus one
	names []nameForm
	// tvdb says the details source is TheTVDB, whose numbers Sonarr names
	// files by. absolute says its running numbers came from that source:
	// the ones HolyArrs counts by place (TMDB, TVmaze) are off by one after
	// any special Sonarr counted, so they place no file.
	tvdb, absolute bool
	// regular is the regular episodes in season and episode order, and at
	// each episode's place in it (-1 for a special).
	regular, at []int
}

func newEpisodeIndex(sh metadata.Show) *episodeIndex {
	x := &episodeIndex{eps: sh.Episodes, refs: make([]mediafiles.EpisodeRef, len(sh.Episodes)), names: make([]nameForm, len(sh.Episodes)), tvdb: sh.Source == "tvdb"}
	var regular []int
	for i, e := range sh.Episodes {
		x.refs[i] = mediafiles.EpisodeRef{ItemID: int64(i + 1), Season: e.Season, Episode: e.Number, Absolute: e.Absolute, AirDay: e.AirDay, AltSeason: e.AltSeason, AltEpisode: e.AltEpisode}
		x.names[i] = sourceForm(e.Name)
		x.absolute = x.absolute || (x.tvdb && e.Season > 0 && e.Absolute > 0)
		if e.Season > 0 {
			regular = append(regular, i)
		}
	}
	x.regular, x.at = x.sorted(regular), make([]int, len(sh.Episodes))
	for i := range x.at {
		x.at[i] = -1
	}
	for k, i := range x.regular {
		x.at[i] = k
	}
	return x
}

// fileMatch is what the matcher makes of one file: its episodes (places
// in the list), how they were found, why there are none, and the season
// its numbers name (numbered false when they name none).
type fileMatch struct {
	idx      []int
	check    string
	why      string
	season   int
	numbered bool
}

// matchFile finds the episodes of one file, in this order: its season and
// episode, in the source's numbers and in release-name numbers, keeping
// the one its episode name agrees with; its running number, only with an
// episode name that agrees or places it; its air day; its episode name
// alone. Every episode of a multi-episode file must be found.
func (x *episodeIndex) matchFile(p releasename.Result, base, order string) fileMatch {
	n := p.Show
	abs, title := sonarrParts(strings.TrimSuffix(base, path.Ext(base)))
	names := namesOf(title)
	if p.Kind.Value == releasename.KindDaily && n.Conf != releasename.Guess {
		// Names for this day only: x.refs has none on purpose, so a file with
		// season and episode numbers keeps the reason those numbers give.
		day := mediafiles.EpisodesOn(n.AirDate, x.refs)
		for i, r := range day {
			day[i].Name = x.eps[r.ItemID-1].Name
			if x.cutFromOther(names.Whole, int(r.ItemID-1)) {
				day[i].Name = "" // cut short, it may be the other's: only the day counts
			}
		}
		picked, why := mediafiles.MatchEpisodes(p, order, day)
		return x.byAirDay(day, picked, n.AirDate, names, why)
	}
	_, why := mediafiles.MatchEpisodes(p, order, x.refs)
	switch {
	case n.Conf == releasename.Guess:
		return fileMatch{why: why}
	case p.Kind.Value == releasename.KindAbsolute:
		return x.byRunningNumber(n.Absolute, n.Special, names, why)
	case len(n.Seasons) == 1 && len(n.Episodes) > 0:
		if plain := releasename.Parse(base, releasename.Hints{Show: true}).Show; plain != nil && len(plain.Seasons) == 0 {
			abs = nil // "Show Rising - 03": the season's third, not a running number beside it
		}
		m := x.bySeasonEpisode(n.Seasons[0], n.Episodes, abs, names, why)
		m.season, m.numbered = n.Seasons[0], true
		return m
	}
	return fileMatch{why: why}
}

// every is, for each number, the first episode ok takes; nil when any
// number has none.
func (x *episodeIndex) every(nums []int, ok func(i, n int) bool) []int {
	out := make([]int, 0, len(nums))
	for _, n := range nums {
		i := 0
		for i < len(x.refs) && !ok(i, n) {
			i++
		}
		if i == len(x.refs) {
			return nil
		}
		out = append(out, i)
	}
	return out
}

func (x *episodeIndex) bySeasonEpisode(season int, nums, abs []int, names fileNames, why string) fileMatch {
	label := fmt.Sprintf("S%02dE%02d", season, nums[0])
	if len(nums) > 1 {
		label += fmt.Sprintf("-E%02d", nums[len(nums)-1])
	}
	stored := x.every(nums, func(i, n int) bool { return x.refs[i].Season == season && x.refs[i].Episode == n })
	named := x.every(nums, func(i, n int) bool { s, e := x.refs[i].Named(); return s == season && e == n })
	// With no name to go by, TheTVDB's own numbers come first: they are
	// the ones Sonarr named the files by. Otherwise release-name numbers
	// come first, as for a download.
	sets := [][]int{named, stored}
	if x.tvdb {
		sets = [][]int{stored, named}
	}
	sets = slices.CompactFunc(slices.DeleteFunc(sets, func(s []int) bool { return s == nil }), slices.Equal[[]int])
	m := x.settle(sets, names, abs, len(nums), true, "number says "+label)
	if m.check == checkByName && !x.sameAcrossSeasons(m.idx, season, names, len(nums)) {
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which is the name of an episode in another season only once read loosely (a leading article, a part number); place it by hand", "number says "+label, names.text)}
	}
	if len(m.idx) == 0 && m.why == "" {
		m.why = why
		if names.any() {
			m.why = fmt.Sprintf("the show has no episode %s, and none is called %q", label, names.text)
		}
	}
	return x.specials(m, label)
}

// byRunningNumber places a file whose only number is a running number,
// with no season and episode and no air day. A release group counts its
// own way: a group that starts again each season, a double episode or a
// recap TheTVDB numbers apart, a special TheTVDB counts in, all shift its
// numbers off TheTVDB's, and nothing in a bare number shows it. So the
// number alone never places the file: its episode name must agree with
// the episode the number gives, or place it by name.
func (x *episodeIndex) byRunningNumber(nums []int, special bool, names fileNames, why string) fileMatch {
	label := runningLabel(nums)
	if !names.any() {
		return fileMatch{why: "running number " + label + " only: numbered by its release group, which can differ from the season layout; link it by hand"}
	}
	var sets [][]int
	if x.absolute {
		// A special takes a running number only when the name says it is
		// one: Sonarr's running numbers count some specials, HolyArrs' none.
		if set := x.every(nums, func(i, n int) bool { return x.eps[i].Absolute == n && (x.eps[i].Season > 0 || special) }); set != nil {
			sets = [][]int{set}
		}
	}
	m := x.settle(sets, names, nil, len(nums), false, "running number says "+label)
	switch {
	case len(m.idx) > 0 || m.why != "":
	case !x.absolute:
		m.why = "the details source gives no running numbers, so running number " + label + " names no episode; place it by hand"
	case len(sets) > 0:
		m.why = fmt.Sprintf("running number %s is %s on TheTVDB, which gives that episode no name to check the file's %q by, and a release group's numbers can differ from the season layout; link it by hand", label, x.refs[sets[0][0]].Label(), names.text)
	default:
		m.why = why
	}
	return m
}

// byAirDay takes the episodes that aired on the day a daily name gives,
// specials included. The day places the file; its name only picks
// among the episodes of that day, and a name that is another episode's,
// or no episode's, leaves it alone (on TheTVDB the second only counts).
// A name with no episode name of that day to check it by leaves it alone
// too, except on TheTVDB, whose air days Sonarr named the file by, when the
// episode a daily Release would fill has no name there.
// With no name that counts, picked is the one of them a daily Release would
// fill; none when the day alone cannot tell several apart.
func (x *episodeIndex) byAirDay(found, picked []mediafiles.EpisodeRef, day string, names fileNames, why string) fileMatch {
	set := make([]int, 0, len(found))
	for _, r := range found {
		set = append(set, int(r.ItemID-1))
	}
	says := "air day says " + day
	if len(set) == 0 {
		m := x.settle(nil, names, nil, 1, false, says)
		if len(m.idx) == 0 && m.why == "" {
			m.why = why
		}
		return m
	}
	byDay := func(check string) fileMatch {
		if len(picked) == 0 {
			return fileMatch{why: why}
		}
		return fileMatch{idx: []int{int(picked[0].ItemID - 1)}, check: check}
	}
	if same := x.namedOf(set, names, found); len(same) > 0 {
		return fileMatch{idx: same, check: checkAgree}
	}
	if !names.any() || x.tvdb && len(picked) == 1 && x.names[picked[0].ItemID-1].Plain == "" {
		return byDay(checkNumber)
	}
	if slices.ContainsFunc(set, func(i int) bool { return x.names[i].Plain == "" }) {
		// Sources may date an episode a day apart; with no name here to
		// check the file's against, the day alone places nothing.
		return fileMatch{why: fmt.Sprintf("%s, name says %q, but the details source gives that day's episode no name to check it by; place it by hand", says, names.text)}
	}
	switch other, many := x.byTitle(names, 1); {
	case other != nil:
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which is %s here; place it by hand", says, names.text, x.refs[other[0]].Label())}
	case many:
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, and more than one episode has that name; place it by hand", says, names.text)}
	case len(set) > 1 && names.Whole.Part > 0 && names.Whole.Base == "":
		return byDay(checkNumber) // "Part 2" is no episode's name: it counts the day's
	case x.tvdb:
		return byDay(checkDisagree)
	}
	return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which no episode here is called; place it by hand", says, names.text)}
}

// namedOf is the episodes of set a file's name names: the one that has that
// very name, else all it agrees with ("Pilot" is "Pilot (1)" and "Pilot (2)"
// in one file), or one for each of its names ("Guest One + Guest Two").
func (x *episodeIndex) namedOf(set []int, names fileNames, day []mediafiles.EpisodeRef) []int {
	of := func(ok func(i int) bool) []int {
		return slices.DeleteFunc(slices.Clone(set), func(i int) bool { return !ok(i) })
	}
	exact := func(f nameForm) []int {
		return of(func(i int) bool { return f.Same(x.names[i]) && !x.cutFromOther(f, i) })
	}
	if one := exact(names.Whole); len(one) == 1 {
		return one
	}
	if same := of(func(i int) bool { return x.verdict([]int{i}, names) == agrees }); len(same) > 0 {
		if slices.ContainsFunc(same[1:], func(i int) bool { return x.names[i].Plain == x.names[same[0]].Plain }) {
			return nil // two episodes with one name: it does not tell which
		}
		if len(same) == 1 && !mediafiles.PartFits(names.Whole.Part, x.refs[same[0]].ItemID, day) {
			return nil // "Reunion Part 2" may be the nameless episode beside "Reunion"
		}
		return same
	}
	var each []int
	for _, f := range names.parts {
		one := exact(f)
		if len(one) != 1 {
			one = of(func(i int) bool { return x.agree(f, i) })
		}
		if len(one) != 1 || slices.Contains(each, one[0]) {
			return nil
		}
		each = append(each, one[0])
	}
	return x.sorted(each)
}

// near says a file's episode name looks like the name of an episode other
// than own (the episodes its numbers give) without being it: cut short,
// read loosely, or one edit in five from it, with as many letters as a
// close name needs (minClose). Such a name may be that episode's, so it
// speaks against the numbers; a name like no episode's (another language,
// an edited title), or like the numbers' own episode ("Tribus" for
// "Tribes"), says nothing against them.
func (x *episodeIndex) near(names fileNames, own []int) bool {
	for _, f := range slices.Concat(names.forCount(1), []nameForm{names.Whole}) {
		if f.Cut {
			return true
		}
		for i, e := range x.names {
			if e.Plain == "" || slices.Contains(own, i) {
				continue
			}
			if f.Agrees(e) || len(f.Plain) >= minClose && len(e.Plain) >= minClose && similarity(f.Plain, e.Plain) >= closeAt {
				return true
			}
		}
	}
	return false
}

type verdict int

const (
	unchecked verdict = iota // no name in the file, or an episode with no name
	agrees
	disagrees
)

// verdict compares a file's episode name with the episodes set: one name
// for each, one name for them all, or the whole name for one episode.
func (x *episodeIndex) verdict(set []int, names fileNames) verdict {
	if !names.any() || slices.ContainsFunc(set, func(i int) bool { return x.names[i].Plain == "" }) {
		return unchecked
	}
	v := x.compare(set, names.forCount(len(set)))
	if v != agrees && x.compare(set, []nameForm{names.Whole}) == agrees {
		return agrees
	}
	return v
}

func (x *episodeIndex) compare(set []int, titles []nameForm) verdict {
	for j, i := range set {
		ok := false
		switch {
		case len(titles) == len(set):
			ok = x.agree(titles[j], i)
		case len(titles) == 1:
			ok = x.agree(titles[0], i)
		default:
			ok = slices.ContainsFunc(titles, func(t nameForm) bool { return x.agree(t, i) })
		}
		if !ok {
			return disagrees
		}
	}
	return agrees
}

// settle picks among the episode sets a file's numbers give, in order of
// trust: the first whose names agree with the file's episode name (or,
// with no name, whose running numbers agree with the file's). When every
// set has names and none agrees, the name and the numbers contradict each
// other: the episode whose name is exactly the file's takes the file;
// else it is left alone, except that TheTVDB's numbers stand (counted as
// a disagreement) when the name is no episode's. A running number that is
// another episode's contradicts the numbers the same way. With no name to
// check, the numbers stand when trusted; with a name and no episode name
// here to check it by, only TheTVDB's numbers, which Sonarr named the
// file by, stand.
func (x *episodeIndex) settle(sets [][]int, names fileNames, abs []int, k int, trusted bool, says string) fileMatch {
	vs := make([]verdict, len(sets))
	for i, s := range sets {
		if vs[i] = x.verdict(s, names); vs[i] == agrees {
			return fileMatch{idx: s, check: checkAgree}
		}
	}
	if !names.any() && x.absolute && len(abs) > 0 {
		if m, ok := x.byFileAbsolute(sets, abs, trusted, says); ok {
			return m
		}
	}
	if names.any() && !x.tvdb && slices.Contains(vs, unchecked) {
		// This source numbers episodes its own way, and gives the episode
		// no name to check the file's against: only the name may place it.
		if byName, _ := x.byTitle(names, k); byName != nil {
			return fileMatch{idx: byName, check: checkByName}
		}
		return fileMatch{why: fmt.Sprintf("%s, name says %q, but the details source gives that episode no name to check it by, and numbers episodes its own way; place it by hand", says, names.text)}
	}
	if names.any() && !slices.Contains(vs, unchecked) {
		switch byName, many := x.byTitle(names, k); {
		case byName != nil && slices.ContainsFunc(sets, func(s []int) bool { return slices.Equal(x.sorted(s), byName) }):
			// The names, read in another order, give the numbers' episodes.
			return fileMatch{idx: byName, check: checkAgree}
		case byName != nil:
			return fileMatch{idx: byName, check: checkByName}
		case many:
			return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, and more than one episode has that name; place it by hand", says, names.text)}
		case len(sets) > 0 && trusted && !x.near(names, slices.Concat(sets...)):
			// The name is no episode's (another language, an edited title):
			// only another episode's name speaks against the numbers.
			return fileMatch{idx: sets[0], check: checkNumber}
		case len(sets) > 0 && x.tvdb && trusted:
			return fileMatch{idx: sets[0], check: checkDisagree}
		case len(sets) > 0:
			return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which no episode here is called; place it by hand", says, names.text)}
		}
		return fileMatch{}
	}
	if !trusted {
		return fileMatch{}
	}
	for i, s := range sets {
		if vs[i] != disagrees {
			return fileMatch{idx: s, check: checkNumber}
		}
	}
	return fileMatch{}
}

// byFileAbsolute checks the numbers' episode sets against the running
// number a nameless file gives beside them ("S01E21 - 022"), on TheTVDB,
// whose running numbers Sonarr wrote. A set whose running numbers are the
// file's agrees. When none is, the two contradict each other: if the
// running number is another episode's, which one is the file's is
// unknown, so it is left alone; if it is no episode's, TheTVDB's numbers
// stand, counted as a disagreement. ok is false when no set has running
// numbers to check (TheTVDB's specials have none here).
func (x *episodeIndex) byFileAbsolute(sets [][]int, abs []int, trusted bool, says string) (fileMatch, bool) {
	checked := false
	for _, s := range sets {
		if len(s) != len(abs) || slices.ContainsFunc(s, func(i int) bool { return x.eps[i].Absolute == 0 }) {
			continue
		}
		if slices.EqualFunc(s, abs, func(i, a int) bool { return x.eps[i].Absolute == a }) {
			return fileMatch{idx: s, check: checkAgree}, true
		}
		checked = true
	}
	switch other := x.every(abs, func(i, a int) bool { return x.eps[i].Season > 0 && x.eps[i].Absolute == a }); {
	case !checked:
		return fileMatch{}, false
	case other != nil:
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, running number %s says %s; place it by hand", says, runningLabel(abs), x.refs[other[0]].Label())}, true
	case trusted && len(sets) > 0:
		return fileMatch{idx: sets[0], check: checkDisagree}, true
	}
	return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, running number %s is no episode's here; place it by hand", says, runningLabel(abs))}, true
}

// runningLabel is running numbers as a file name gives them: "22",
// "1-2".
func runningLabel(nums []int) string {
	label := strconv.Itoa(nums[0])
	if len(nums) > 1 {
		label += "-" + strconv.Itoa(nums[len(nums)-1])
	}
	return label
}

// byTitle finds the episodes a file's episode name places it on when its
// numbers do not: each name must be exactly one episode's name (a part
// number may be written another way; a cut-short name only when it is
// the whole of one episode's name and starts no other's), with no missing
// part number read leniently, and the file must not get more episodes
// than it holds. many says a name is several episodes'.
func (x *episodeIndex) byTitle(names fileNames, k int) ([]int, bool) {
	try := func(titles []nameForm) ([]int, bool) {
		var out []int
		for _, t := range titles {
			var hits []int
			for i := range x.names {
				if t.Same(x.names[i]) {
					hits = append(hits, i)
				}
			}
			if t.Cut && len(hits) == 1 && x.startsAnother(t, hits[0]) {
				return nil, false
			}
			switch {
			case len(hits) > 1:
				return nil, true
			case len(hits) == 0:
				return nil, false
			case !slices.Contains(out, hits[0]):
				out = append(out, hits[0])
			}
		}
		if len(out) > k {
			return nil, false
		}
		return x.sorted(out), false
	}
	out, many := try(names.forCount(k))
	if out == nil && !many && len(names.parts) > 1 && len(names.parts) <= k {
		out, many = try([]nameForm{names.Whole})
	}
	return out, many
}

// sorted is a copy of the episode places in season and episode order.
func (x *episodeIndex) sorted(idx []int) []int {
	out := slices.Clone(idx)
	slices.SortFunc(out, func(a, b int) int {
		return cmp.Or(cmp.Compare(x.eps[a].Season, x.eps[b].Season), cmp.Compare(x.eps[a].Number, x.eps[b].Number))
	})
	return out
}

// specials leaves alone a special its numbers alone placed, on a details
// source other than TheTVDB: sources number specials each their own way,
// and Sonarr named the file by TheTVDB's.
func (x *episodeIndex) specials(m fileMatch, label string) fileMatch {
	if x.tvdb || m.check == checkAgree || m.check == checkByName {
		return m
	}
	if slices.ContainsFunc(m.idx, func(i int) bool { return x.eps[i].Season == 0 }) {
		return fileMatch{why: label + " is a special, and specials are numbered differently on each details source: it is linked only when the episode name in the file agrees"}
	}
	return m
}
