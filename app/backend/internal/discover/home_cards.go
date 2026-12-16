package discover

import (
	"fmt"
	"net/http"
	"time"
)

// homeAirDay is the day an episode airs (YYYY-MM-DD) and the time Home sends
// for it. A timed episode is shown on the server's local day and sent with
// its offset, so its first ten characters are that day. A day-only episode
// is stored at the start of its day (midnight UTC), so its own air day is
// used and sent as it is.
func homeAirDay(at string, timed bool, airDay string, loc *time.Location) (day, sent string) {
	t, err := time.Parse(time.RFC3339, at)
	switch {
	case timed && err == nil:
		t = t.In(loc)
		return t.Format("2006-01-02"), t.Format(time.RFC3339)
	case !timed && len(airDay) >= 10:
		return airDay[:10], airDay[:10]
	case !timed && err == nil:
		d := t.UTC().Format("2006-01-02")
		return d, d
	}
	return at[:min(len(at), 10)], at
}

// homeDayLabel writes a YYYY-MM-DD day as "Jan 2", or leaves it as it is.
func homeDayLabel(day string) string {
	if t, err := time.Parse("2006-01-02", day); err == nil {
		return t.Format("Jan 2")
	}
	return day
}

// homeNames puts the cards' movie and show names in the asking page's
// language, like the Library and Explore.
func (h *Handlers) homeNames(r *http.Request, rows ...[]HomeCard) {
	var ids []int64
	for _, cs := range rows {
		for _, c := range cs {
			if c.Kind == "movie" || c.Kind == "show" {
				ids = append(ids, c.TitleID)
			}
		}
	}
	names := h.localNames(r, ids)
	for _, cs := range rows {
		for i := range cs {
			if n, ok := names[cs[i].TitleID]; ok && (cs[i].Kind == "movie" || cs[i].Kind == "show") {
				cs[i].Name = n
			}
		}
	}
}

// homeShowLine says what is new on a show: the whole show, a whole season
// or some episodes of the season.
func homeShowLine(newShow bool, season, fresh, inSeason int) string {
	switch {
	case newShow:
		return "New show"
	case fresh > 1 && fresh >= inSeason:
		return fmt.Sprintf("Season %d added", season)
	case fresh == 1:
		return fmt.Sprintf("S%d · 1 new episode", season)
	default:
		return fmt.Sprintf("S%d · %d new episodes", season, fresh)
	}
}

// homeArtistLine names an artist's new albums: the album, or how many.
func homeArtistLine(n int, albums []homeAlbum) string {
	switch {
	case n == 1:
		return albums[0].Name
	case n > 1:
		return fmt.Sprintf("%d new albums", n)
	}
	return "New music"
}
