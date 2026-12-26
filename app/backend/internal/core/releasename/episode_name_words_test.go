package releasename

import (
	"slices"
	"testing"
)

// A word of the episode's own name is not a tag; the same word as a tag is.
func TestEpisodeNameWordsAreNotTags(t *testing.T) {
	for _, c := range []struct {
		name   string
		fix    int
		extras bool
	}{
		{"Show.S01E05.The.Real.Thing.1080p.WEB.H264-GRP", 0, false},
		{"Show.S01E05.Real.Steel.1080p.WEB.H264-GRP", 0, false},
		{"Show.S01E05.Keeping.It.Real.Honest.1080p.WEB.H264-GRP", 0, false},
		{"Show.S01E05E06.The.Real.Thing.1080p.WEB.H264-GRP", 0, false},
		{"Show.2024.05.06.The.Real.Thing.1080p.WEB.H264-GRP", 0, false},
		{"Show.S01E05.A.Proper.Goodbye.1080p.WEB.H264-GRP", 0, false},
		{"Show.S02E03.The.Trailer.1080p.WEB.H264-GRP", 0, false},
		{"Show.S02E03.Trailer.Trash.1080p.WEB.H264-GRP", 0, false},
		{"Show.S02E03.Trailer.Park.Life.1080p.WEB.H264-GRP", 0, false},
		{"Show.S02E03.The.Extras.1080p.WEB.H264-GRP", 0, false},
		// A real trailer often has more words, and never passes for the episode.
		{"Show.S02E03.Trailer.Hd.1080p.WEB.H264-GRP", 0, true},
		{"show.s02e03.trailer.subbed.1080p.web.h264-GRP", 0, true},
		{"Show.S02E03.Trailer.Oficial.1080p.WEB.H264-GRP", 0, true},
		{"Show.S00E05.Trailer.for.Season.2.1080p.WEB.H264-GRP", 0, true},
		// A tag after the name still counts.
		{"Show.S01E05.The.Real.Thing.PROPER.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.The.Real.Thing.REAL.PROPER.1080p.WEB.H264-GRP", 2, false},
		{"Show.S01E05.The.Real.Thing.1080p.REPACK.WEB.H264-GRP", 1, false},
		{"Show.S02E03.The.Trailer.Extras.1080p.WEB.H264-GRP", 0, true},
		{"Show.S01E05.Plan.A.PROPER.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.Plan.A.Proper.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.REAL.READNFO.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.Some.Name.REAL.DIRFIX.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.REAL.NORDiC.1080p.WEB.H264-GRP", 1, false},
		{"show.s01e05.real.readnfo.1080p.web.h264-GRP", 1, false},
		{"Show.S01E05.Some.Name.Real.Dirfix.1080p.WEB.H264-GRP", 1, false},
		{"show.s01e05.proper.real.readnfo.1080p.web.h264-GRP", 2, false},
		{"Show.S02E03.Trailer.SUBBED.1080p.WEB.H264-GRP", 0, true},
		// With no name the words are tags, as before.
		{"Show.S01E05.REAL.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.PROPER.1080p.WEB.H264-GRP", 1, false},
		{"Show.S01E05.PROPER.REAL.1080p.WEB.H264-GRP", 2, false},
		{"Show.S01E05.REAL.PROPER.1080p.WEB.H264-GRP", 2, false},
		{"Show.S02E03.Extras.1080p.WEB.H264-GRP", 0, true},
		{"Show.S02E03.Trailer.1080p.WEB.H264-GRP", 0, true},
		{"Show.S02.Extras.1080p.WEB.H264-GRP", 0, true},
	} {
		r := Parse(c.name, Hints{Show: true})
		if !r.IsShow() || r.Fix != c.fix || slices.Contains(r.Flags, "extras") != c.extras {
			t.Errorf("%s: show %v, fix %d, flags %v; want fix %d, extras %v", c.name, r.IsShow(), r.Fix, r.Flags, c.fix, c.extras)
		}
		if r.Resolution.Value != 1080 || r.Group.Value != "GRP" {
			t.Errorf("%s: resolution %d, group %q", c.name, r.Resolution.Value, r.Group.Value)
		}
	}
}

// "1920x800" is a cropped frame size, not season 1920; a season named by a
// year stays one.
func TestFrameSizeIsNotAnEpisode(t *testing.T) {
	for _, name := range []string{
		"Movie.2020.1920x800.BluRay.x264-GRP",
		"Movie.2020.1920x804.BluRay.x264-GRP",
		"Movie.2020.BluRay.1920x816.x264-GRP",
		"Movie.2020.1916x796.BluRay.x264-GRP",
		"Movie.2020.1912x800.BluRay.x264-GRP",
		"Movie.2020.1920x1080.BluRay.x264-GRP",
	} {
		if r := Parse(name, Hints{}); r.IsShow() || r.Title.Value != "Movie" || r.Year.Value != 2020 || r.Resolution.Value != 1080 {
			t.Errorf("%s: show %v, title %q, year %d, resolution %d", name, r.IsShow(), r.Title.Value, r.Year.Value, r.Resolution.Value)
		}
	}
	for name, ep := range map[string]int{"Show.2016x05.1080p.WEB-GRP": 5, "Show.2016x310.1080p.WEB-GRP": 310, "Show.S01E05.1920x800.WEB-GRP": 5} {
		if r := Parse(name, Hints{}); !r.IsShow() || r.Show.Episodes[0] != ep {
			t.Errorf("%s: %+v", name, r.Show)
		}
	}
}
