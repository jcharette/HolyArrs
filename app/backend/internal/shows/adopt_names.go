package shows

import (
	"regexp"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Episode names, as the file matcher compares them: a name read from a
// file against the names the details source gives.

const (
	// minClose is how many letters and digits both names need before a
	// close name may confirm an episode (see episodeIndex.close).
	minClose = 8
	// closeAt is the least similarity of a close name.
	closeAt = 0.8
)

// reDigits is a run of digits in a plain name.
var reDigits = regexp.MustCompile(`\d+`)

// The name forms live in releasename, shared with the download matcher.
type nameForm = releasename.NameForm

func plainTitle(s string) string   { return releasename.PlainTitle(s) }
func formOf(s string) nameForm     { return releasename.FormOf(s) }
func sourceForm(s string) nameForm { return releasename.SourceForm(s) }
func standInNumber(s string) int   { return releasename.StandInNumber(s) }

// sameAcrossSeasons says a file numbered in season, which its name put on
// the episodes idx, may go there: an episode in another season, when the
// show has the file's season, needs a name exactly its own, leading
// article and part number as written ("Reunion" is not "The Reunion").
func (x *episodeIndex) sameAcrossSeasons(idx []int, season int, names fileNames, k int) bool {
	if !slices.ContainsFunc(x.eps, func(e metadata.Episode) bool { return e.Season == season }) {
		return true
	}
	titles := append(slices.Clone(names.forCount(k)), names.Whole)
	for _, j := range idx {
		if x.eps[j].Season != season && !slices.ContainsFunc(titles, func(t nameForm) bool { return t.Whole != "" && t.Whole == x.names[j].Whole }) {
			return false
		}
	}
	return true
}

// titleAgrees says the episode name read from a file names the episode
// called ep.
func titleAgrees(file, ep string) bool { return formOf(file).Agrees(sourceForm(ep)) }

// agree says the name f read from a file names episode i: the names agree,
// a name cut short starting no other episode's name, or f is close enough
// to confirm it.
func (x *episodeIndex) agree(f nameForm, i int) bool {
	if !f.Agrees(x.names[i]) {
		return x.close(f, i)
	}
	return !x.cutFromOther(f, i)
}

// startsAnother says the name f, cut short, starts the name of an episode
// other than i: it may be that one's name cut, not i's.
func (x *episodeIndex) startsAnother(f nameForm, i int) bool {
	for k, o := range x.names {
		if k != i && strings.HasPrefix(o.Plain, f.Plain) {
			return true
		}
	}
	return false
}

// cutFromOther says the name f was cut short and may be another episode's
// than i's.
func (x *episodeIndex) cutFromOther(f nameForm, i int) bool { return f.Cut && x.startsAnother(f, i) }

// close says a name read from a file is close to episode i's name, though
// not the same: two sources may spell one name a little apart ("The
// Colour of Magic", "The Color of Magic"). It only confirms the episode a
// file's numbers give; it never moves a file to another. Both names have
// at least minClose letters and digits, the same digits in the same order
// and no two different part numbers; their similarity, one less the
// Levenshtein edit distance over the longer length, both in letters and
// digits, is at least closeAt (one edit in five); and every other
// episode's name is further from the file's name.
func (x *episodeIndex) close(f nameForm, i int) bool {
	e := x.names[i]
	if f.Cut || len(f.Plain) < minClose || len(e.Plain) < minClose || f.Part > 0 && e.Part > 0 && f.Part != e.Part ||
		!slices.Equal(reDigits.FindAllString(f.Plain, -1), reDigits.FindAllString(e.Plain, -1)) {
		return false
	}
	s := similarity(f.Plain, e.Plain)
	if s < closeAt {
		return false
	}
	for k, o := range x.names {
		if k == i || o.Plain == "" {
			continue
		}
		if f.Agrees(o) || bestSimilarity(f.Plain, o.Plain) >= s && similarity(f.Plain, o.Plain) >= s {
			return false
		}
	}
	return true
}

// similarity is one less the Levenshtein distance of a and b over the
// longer length, in runes: 1 for the same, 0 for nothing alike.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	n := max(len(ra), len(rb))
	if n == 0 {
		return 1
	}
	prev, cur := make([]int, len(rb)+1), make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			sub := prev[j-1]
			if ra[i-1] != rb[j-1] {
				sub++
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, sub)
		}
		prev, cur = cur, prev
	}
	return 1 - float64(prev[len(rb)])/float64(n)
}

// bestSimilarity is the most similarity two names of these lengths can
// have, which saves working it out for names far apart in length.
func bestSimilarity(a, b string) float64 {
	la, lb := len([]rune(a)), len([]rune(b))
	if n := max(la, lb); n > 0 {
		return 1 - float64(max(la, lb)-min(la, lb))/float64(n)
	}
	return 1
}

// fileNames is the episode name a file name gives: whole, and split into
// one name for each episode of a multi-episode file ("Pilot (1) + Pilot
// (2)"). One episode may itself be called "Fire + Ice", so the whole name
// is kept too.
type fileNames struct {
	text  string
	Whole nameForm
	parts []nameForm
}

func namesOf(t string) fileNames {
	n := fileNames{text: t, Whole: formOf(t)}
	if n.Whole.Plain == "" {
		return fileNames{}
	}
	for _, p := range strings.Split(t, " + ") {
		if f := formOf(p); f.Plain != "" {
			n.parts = append(n.parts, f)
		}
	}
	return n
}

func (n fileNames) any() bool { return n.Whole.Plain != "" }

// forCount is the names to set against k episodes: the parts, when there
// are no more of them than episodes, else the whole name.
func (n fileNames) forCount(k int) []nameForm {
	if len(n.parts) > 0 && len(n.parts) <= k {
		return n.parts
	}
	return []nameForm{n.Whole}
}
