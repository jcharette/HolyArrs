package releasename

import (
	"slices"
	"strings"
)

// nameWordTags are the tag words an episode's own name often holds ("The
// Real Thing", "The Trailer", "A Proper Goodbye"). Read as tags they make a
// first release a fixed one, or an episode only extras.
var nameWordTags = setOf("real", "proper", "trailer", "extras", "featurette", "featurettes")

// dropNameWords leaves out of tags, the words after an episode's numbers,
// the ones of nameWordTags that belong to the episode's name. The name ends
// at the first tag. A word all in capitals is a tag, as scene names write
// them ("REAL.READNFO", "Plan.A.PROPER"). A word after "a", "an" or "the" is
// part of the name, and so is "real" before another plain word (not
// "real.readnfo"); "proper" needs both. "trailer" is also part of it in
// "Trailer Park" and "Trailer Trash", but not before any other word:
// "Trailer.Hd" and "Trailer.Oficial" are real trailers, which must not pass
// for the episode. Any other is a tag ("S01E05.Extras.1080p"). A season or a
// whole show (kind) names no episode, so all of its tags stay.
func dropNameWords(kind string, tags []string) []string {
	if kind == KindSeasonPack || kind == KindMultiSeason || kind == KindComplete {
		return tags
	}
	var out []string
	for i, tag := range tags {
		t := strings.ToLower(tag)
		if !nameWordTags[t] {
			if isTag(t) {
				return append(out, tags[i:]...)
			}
			out = append(out, tag)
			continue
		}
		after := i > 0 && slices.Contains([]string{"a", "an", "the"}, strings.ToLower(tags[i-1]))
		before := i+1 < len(tags) && !allCaps(tags[i+1]) && plainWord(strings.ToLower(tags[i+1]))
		inName := after
		switch t {
		case "proper":
			inName = after && before
		case "real":
			inName = after || before && !slices.Contains([]string{"readnfo", "dirfix", "nfofix"}, strings.ToLower(tags[i+1]))
		case "trailer":
			inName = after || before && slices.Contains([]string{"park", "trash"}, strings.ToLower(tags[i+1]))
		}
		if allCaps(tag) || !inName {
			return append(out, tags[i:]...)
		}
	}
	return out
}

// allCaps says a word has letters and none of them is lower case. One letter
// ("I", "A") says nothing.
func allCaps(w string) bool {
	return len(w) > 1 && w == strings.ToUpper(w) && w != strings.ToLower(w)
}
