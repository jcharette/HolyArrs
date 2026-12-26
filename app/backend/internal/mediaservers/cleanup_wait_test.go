package mediaservers

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const waitDay = 24 * time.Hour

// Changing a rule's wait: a longer one reaches the titles already on Leaving
// soon, counted from the day they were picked; a shorter one leaves them the
// date they were shown, so nothing goes without its notice.
func TestCleanupWaitChanged(t *testing.T) {
	for _, c := range []struct {
		name       string
		from, to   int
		leaves     int // days after the mark
		early, due int // days after the mark of a run that keeps it, and of one that deletes it
	}{
		{"longer", 3, 30, 30, 4, 31},
		{"longer than no days left", 3, 4, 4, 3, 5},
		{"shorter keeps the date shown", 30, 3, 30, 4, 31},
		{"no wait keeps the date shown", 7, 0, 7, 6, 8},
		{"not changed", 7, 7, 7, 6, 8},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, movie, cl, calls := cleanupWorld(t, 4)
			ctx := context.Background()
			start := time.Now().UTC().Add(time.Hour)
			at := func(days int) { cl.Now = func() time.Time { return start.AddDate(0, 0, days).Add(time.Minute) } }
			cl.Now = func() time.Time { return start }
			rule := saveRule(t, w, CleanupRule{GraceDays: c.from, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
			if res, err := cl.Run(ctx, domain.System); err != nil || res.Marked != 1 {
				t.Fatalf("first run: %+v %v", res, err)
			}
			rule.GraceDays = c.to
			if err := updateCleanupRule(ctx, w.s, &rule, domain.System); err != nil {
				t.Fatal(err)
			}
			at(c.early)
			res, err := cl.Run(ctx, domain.System)
			if err != nil || res.Removed != 0 || res.Marked != 0 || len(*calls) != 0 {
				t.Fatalf("day %d: %+v %v", c.early, res, err)
			}
			marks, err := listCleanupMarks(ctx, w.s.Read())
			if err != nil {
				t.Fatal(err)
			}
			if m := marks[movie]; !m.MarkedAt.Equal(start) || !m.LeavesAt.Equal(start.AddDate(0, 0, c.leaves)) {
				t.Fatalf("mark %+v, want it to leave %d days after %v", m, c.leaves, start)
			}
			at(c.due)
			if res, err = cl.Run(ctx, domain.System); err != nil || res.Removed != 1 {
				t.Fatalf("day %d: %+v %v", c.due, res, err)
			}
		})
	}
}

// A title another rule picks now waits at least as long as that rule says.
func TestCleanupWaitOfTheRuleThatTakesOver(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 4)
	ctx := context.Background()
	short := saveRule(t, w, CleanupRule{Name: "short", GraceDays: 3, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	long := saveRule(t, w, CleanupRule{Name: "long", GraceDays: 30, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, err := c.Run(ctx, domain.System); err != nil || res.Marked != 1 {
		t.Fatalf("first run: %+v %v", res, err)
	}
	short.Conditions.LastWatchedDays = intp(3000) // no longer picks it
	if err := updateCleanupRule(ctx, w.s, &short, domain.System); err != nil {
		t.Fatal(err)
	}
	c.Now = func() time.Time { return time.Now().AddDate(0, 0, 4) }
	if res, err := c.Run(ctx, domain.System); err != nil || res.Removed != 0 || res.Unmarked != 0 {
		t.Fatalf("taken over: %+v %v", res, err)
	}
	marks, err := listCleanupMarks(ctx, w.s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if m := marks[movie]; m.RuleID != long.ID || m.LeavesAt.Sub(m.MarkedAt) != 30*waitDay {
		t.Fatalf("mark %+v", m)
	}
}

// Episodes on Leaving soon follow a changed wait the same way.
func TestCleanupEpisodeWaitChanged(t *testing.T) {
	for _, c := range []struct {
		name             string
		from, to, leaves int
	}{{"longer", 3, 30, 30}, {"shorter", 30, 3, 30}} {
		t.Run(c.name, func(t *testing.T) {
			w, _, ids, cl, calls := episodeWorld(t)
			ctx := context.Background()
			rule := saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: c.from, Conditions: CleanupConditions{KeepNewest: intp(2)}})
			if res, err := cl.Run(ctx, domain.System); err != nil || res.Marked != 2 {
				t.Fatalf("first run: %+v %v", res, err)
			}
			rule.GraceDays = c.to
			if err := updateCleanupRule(ctx, w.s, &rule, domain.System); err != nil {
				t.Fatal(err)
			}
			cl.Now = func() time.Time { return time.Now().AddDate(0, 0, 4) }
			if res, err := cl.Run(ctx, domain.System); err != nil || res.RemovedEpisodes != 0 || len(*calls) != 0 {
				t.Fatalf("day 4: %+v %v", res, err)
			}
			marks, err := listEpisodeMarks(ctx, w.s.Read())
			if err != nil {
				t.Fatal(err)
			}
			if m := marks[ids[0]]; m.LeavesAt.Sub(m.MarkedAt) != time.Duration(c.leaves)*waitDay {
				t.Fatalf("mark %+v", m)
			}
		})
	}
}

// Saving a rule that has been on for weeks: it needs no new preview while it
// picks the same titles, and a wait that is not sent stays as it was.
func TestCleanupRuleSavedWhileOn(t *testing.T) {
	w, _, c, _ := cleanupWorld(t, 4)
	do := cleanupMux(w, c)
	rule := saveRule(t, w, CleanupRule{Name: "Old", GraceDays: 7, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	execSQL(t, w, "UPDATE cleanup_rules SET previewed_at = ?", database.FormatTime(time.Now().AddDate(0, 0, -10)))
	for _, s := range []struct {
		name, state, wait string
		watched           int
		code, days        int // the answer, and the wait saved after it
	}{
		{"longer", "on", `"grace_days":30,`, 0, http.StatusOK, 30},
		{"shorter", "on", `"grace_days":3,`, 0, http.StatusOK, 3},
		{"no wait sent", "on", ``, 0, http.StatusOK, 3},
		{"empty wait", "on", `"grace_days":null,`, 0, http.StatusOK, 3},
		{"0 typed on purpose", "on", `"grace_days":0,`, 0, http.StatusOK, 0},
		{"picks something else", "on", `"grace_days":30,`, 5, http.StatusConflict, 0},
		{"off", "off", `"grace_days":30,`, 0, http.StatusOK, 30},
		{"on again", "on", `"grace_days":30,`, 0, http.StatusConflict, 30},
	} {
		rec := do(nil, "PUT", "/api/v1/library/cleanup-rules/"+strconv.FormatInt(rule.ID, 10),
			fmt.Sprintf(`{"name":"Old","kind":"movie","state":%q,%s"conditions":{"last_watched_days":%d}}`, s.state, s.wait, s.watched))
		got, err := getCleanupRule(context.Background(), w.s.Read(), rule.ID)
		if rec.Code != s.code || err != nil || got.GraceDays != s.days {
			t.Fatalf("%s: %d %s, saved wait %d, %v", s.name, rec.Code, rec.Body, got.GraceDays, err)
		}
	}
	rec := do(nil, "POST", "/api/v1/library/cleanup-rules", `{"name":"New","kind":"movie","conditions":{"last_watched_days":0}}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"grace_days":14`) {
		t.Fatalf("new rule without a wait: %d %s", rec.Code, rec.Body)
	}
}
