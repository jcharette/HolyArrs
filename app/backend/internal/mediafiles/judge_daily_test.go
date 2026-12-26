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
