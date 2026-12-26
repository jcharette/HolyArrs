package sources

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A daily show's feed Release named by its air day is matched the way a
// search matches it.
func TestFeed_DailyShowByAirDay(t *testing.T) {
	day := time.Now().UTC().AddDate(0, 0, -3)
	lf := &liveFeed{}
	lf.set(feedOf(item("Copper Valley "+day.Format("2006 01 02")+" Ron Howard 1080p WEB h264-EDITH", time.Now().Add(-time.Hour), 50, "")))
	f := seedShow(t, lf.url(t), nil)
	_ = f.s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE titles SET episode_order = 'daily' WHERE id = ?", f.titleID); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE items SET air_day = ? WHERE id = ?", day.Format("2006-01-02"), f.items["S02E01"])
		return err
	})
	sr := &Searcher{Store: f.s}
	j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil)
	if j.State != "done" {
		t.Fatalf("feed job %s %v", j.State, j.Error)
	}
	if st := f.state(t, "S02E01"); st != mediafiles.SlotChosen {
		var why string
		_ = f.s.Read().QueryRow("SELECT coalesce(last_reason,'') FROM slots WHERE id = ?", f.slots["S02E01"]).Scan(&why)
		t.Fatalf("daily feed episode %s (%s) result %+v", st, why, j.Result)
	}
}

// Two episodes aired on one day: Releases that tell which one they are fill
// each by itself, from the feed and from a season search; one that gives only
// the day fills neither.
func TestTwoEpisodesOnOneDay(t *testing.T) {
	day := time.Now().UTC().AddDate(0, 0, -7)
	name := func(which string) string {
		return "Copper.Valley." + day.Format("2006.01.02") + which + ".1080p.WEB-DL.H.264-NIGHTDESK"
	}
	for _, c := range []struct {
		name     string
		releases [2]string
		each     bool
	}{
		{"part numbers", [2]string{name(".Part.1"), name(".Part.2")}, true},
		{"episode names", [2]string{name(".Guest.One"), name(".Guest.Two")}, true},
		{"the day alone", [2]string{name(""), name("")}, false},
	} {
		for _, kind := range []string{jobs.KindFeedCheck, jobs.KindSearchSeason} {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				var srv string
				if kind == jobs.KindFeedCheck {
					lf := &liveFeed{}
					lf.set(feedOf(item(c.releases[0], time.Now().Add(-time.Hour), 50, ""), item(c.releases[1], time.Now().Add(-time.Hour), 50, "")))
					srv = lf.url(t)
				} else {
					srv = (&tvServer{answer: func(url.Values) []string { return c.releases[:] }}).start(t)
				}
				f := seedShow(t, srv, nil)
				exec(t, f.fixture, "UPDATE titles SET episode_order = 'daily' WHERE id = ?", f.titleID)
				for label, guest := range map[string]string{"S02E01": "Guest One", "S02E02": "Guest Two"} {
					exec(t, f.fixture, "UPDATE items SET air_day = ?, air_date = ?, name = ? WHERE id = ?", day.Format("2006-01-02"), day.Format(time.RFC3339), guest, f.items[label])
					exec(t, f.fixture, "UPDATE slots SET state = 'wanted' WHERE id = ?", f.slots[label])
				}
				sr := &Searcher{Store: f.s}
				if kind == jobs.KindFeedCheck {
					runKind(t, f.fixture, sr, kind, nil, nil)
				} else {
					runKind(t, f.fixture, sr, kind, &domain.Subject{Type: "part", ID: f.parts[2]}, map[string]any{"version_id": f.verID})
				}
				for i, label := range []string{"S02E01", "S02E02"} {
					var n int
					if err := f.s.Read().QueryRow("SELECT count(*) FROM releases WHERE name = ? AND state = 'chosen' AND matched_slot_ids = json_array(?)", c.releases[i], f.slots[label]).Scan(&n); err != nil {
						t.Fatal(err)
					}
					if chosen := f.state(t, label) == mediafiles.SlotChosen; chosen != c.each || c.each && n != 1 {
						t.Errorf("%s: chosen %v, by its own release %d", label, chosen, n)
					}
				}
			})
		}
	}
}
