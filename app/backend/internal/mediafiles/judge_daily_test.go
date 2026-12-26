package mediafiles

import (
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A daily Release holds one episode, also when several aired that day.
func TestMatchEpisodesSameDay(t *testing.T) {
	const day = "2026-03-14"
	one := EpisodeRef{ItemID: 1, Season: 12, Episode: 31, AirDay: day, Name: "Guest One"}
	two := EpisodeRef{ItemID: 2, Season: 12, Episode: 32, AirDay: day, Name: "Guest Two"}
	special := EpisodeRef{ItemID: 3, Season: 0, Episode: 4, AirDay: day, Name: "Backstage"}
	other := EpisodeRef{ItemID: 4, Season: 12, Episode: 33, AirDay: "2026-03-15", Name: "Guest Three"}
	third := EpisodeRef{ItemID: 33, Season: 12, Episode: 33, AirDay: day, Name: "TBA"}
	named := func(e EpisodeRef, name string) EpisodeRef { e.Name = name; return e }
	for _, c := range []struct {
		name, release string
		eps           []EpisodeRef
		want          int64
	}{
		{"one that day", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []EpisodeRef{one, other}, 1},
		{"only a special that day", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []EpisodeRef{special, other}, 3},
		{"a special gives way", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []EpisodeRef{special, one, other}, 1},
		{"two that day", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 0},
		{"two, one named", "Night.Talk.2026.03.14.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 2},
		{"the special named", "Night.Talk.2026.03.14.Backstage.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 3},
		{"part 1", "Night.Talk.2026.03.14.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{two, special, one}, 1},
		{"part 2", "Night.Talk.2026.03.14.Part2.1080p.WEB.H264-GRP", []EpisodeRef{two, special, one}, 2},
		{"part 2 and more words", "Night.Talk.2026.03.14.Part.2.With.Guests.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 0},
		{"part 3 of two", "Night.Talk.2026.03.14.Part.3.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 0},
		{"part 2 of one", "Night.Talk.2026.03.14.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{one, special}, 0},
		{"part 2 of another name", "Night.Talk.2026.03.14.The.Wedding.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part two in words", "Night.Talk.2026.03.14.Part.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two, special}, 2},
		{"part II", "Night.Talk.2026.03.14.Part.II.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 2},
		{"a word that starts like a part", "Night.Talk.2026.03.14.Party.Time.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 2 of a story begun earlier", "Night.Talk.2026.03.14.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (2)"), named(two, "The Trial (3)")}, 1},
		{"part 1 is the second that day", "Night.Talk.2026.03.14.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Season Finale"), named(two, "Reunion Part 1")}, 2},
		{"part 1 of two stories", "Night.Talk.2026.03.14.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (1)"), named(two, "Reunion Part 1")}, 0},
		{"part no name that day has", "Night.Talk.2026.03.14.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (2)"), named(two, "The Trial (3)")}, 0},
		{"part 1 and 2", "Night.Talk.2026.03.14.Part.1.and.2.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 1-2", "Night.Talk.2026.03.14.Part.1-2.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 1, but the name of the second", "Night.Talk.2026.03.14.Part.1.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 2 and the name of the second", "Night.Talk.2026.03.14.Part.2.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 2 of the first, the second has no name", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(two, "TBA")}, 0},
		{"part 1 of the first, the second has no name", "Night.Talk.2026.03.14.Reunion.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(two, "TBA")}, 1},
		{"part 1 of the second, both have names", "Night.Talk.2026.03.14.Reunion.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Season Finale"), named(two, "Reunion")}, 2},
		{"part 2 of the first, both have names", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), two}, 1},
		{"part 2 of the special, the only regular has no name", "Night.Talk.2026.03.14.Backstage.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "TBA"), special}, 3},
		{"both parts, each with its name", "Night.Talk.2026.03.14.Part.1.Guest.One.Part.2.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 1 with both names", "Night.Talk.2026.03.14.Part.1.Guest.One.and.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 1 2", "Night.Talk.2026.03.14.Part.1.2.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"part 2 after a tag word", "Night.Talk.2026.03.14.Reunion.Extended.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(two, "Reunion (2)")}, 0},
		{"part 2, and the third that day has no name", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Season Finale"), named(two, "Reunion"), third}, 0},
		{"part 1, and the third that day has no name", "Night.Talk.2026.03.14.Reunion.Part.1.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Season Finale"), named(two, "Reunion"), third}, 2},
		{"part 3 of three", "Night.Talk.2026.03.14.Part.3.1080p.WEB.H264-GRP", []EpisodeRef{one, two, third}, 33},
		{"part 2 and the name of the one without a part", "Night.Talk.2026.03.14.Part.2.Reunion.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (2)"), named(two, "Reunion")}, 0},
		{"part 1 and the name of the one without a part", "Night.Talk.2026.03.14.Part.1.Guest.Two.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (1)"), two}, 0},
		{"part 2 beside a name in its letters", "Night.Talk.2026.03.14.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Art"), two}, 2},
		{"Portuguese with its sound", "Night.Talk.2026.03.14.Guest.Two.1080p.PT.5.1.WEB.H264-GRP", []EpisodeRef{one, two}, 2},
		{"part 2 with the special's name", "Night.Talk.2026.03.14.Part.2.Backstage.1080p.WEB.H264-GRP", []EpisodeRef{one, special}, 0},
		{"the special's name before a tag and a part", "Night.Talk.2026.03.14.Backstage.Extended.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{one, special}, 0},
		{"a name in another script", "Night.Talk.2026.03.14.嘉宾二.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "嘉宾一"), named(two, "嘉宾二")}, 2},
		{"part 2 of the only regular episode", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), special}, 1},
		{"part 2 before the name both have", "Night.Talk.2026.03.14.Part.2.The.Trial.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (1)"), named(two, "The Trial (2)")}, 0},
		{"part 2 before a name only part 1 has", "Night.Talk.2026.03.14.Part.2.The.Trial.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "The Trial (1)"), named(two, "TBA")}, 0},
		{"a name that starts with its part", "Night.Talk.2026.03.14.Part.2.The.Trial.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Part 2: The Trial"), named(two, "After Show")}, 1},
		{"part 1 - part 2", "Night.Talk.2026.03.14.Part.1.-.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
		{"the name beside its part 2", "Night.Talk.2026.03.14.Reunion.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(two, "Reunion (2)")}, 1},
		{"part 2 beside the name", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(two, "Reunion (2)")}, 2},
		{"the special is part 2", "Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP", []EpisodeRef{named(one, "Reunion"), named(special, "Reunion Part 2")}, 3},
		{"none that day", "Night.Talk.2026.03.16.1080p.WEB.H264-GRP", []EpisodeRef{one, two}, 0},
	} {
		got, why := MatchEpisodes(releasename.Parse(c.release, releasename.Hints{Show: true}), "daily", c.eps)
		if c.want == 0 {
			if len(got) != 0 || !strings.Contains(why, "aired on") {
				t.Errorf("%s: %+v %q", c.name, got, why)
			}
			continue
		}
		if len(got) != 1 || got[0].ItemID != c.want || why != "" {
			t.Errorf("%s: %+v %q", c.name, got, why)
		}
	}
}
