package sources

import (
	"context"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// One search that picks a Release per episode stops at the Source's limit:
// its own picks are not saved yet, but count. Another Source still fills the
// rest, and a Release that is held is not a pick yet.
func TestPickShowStopsAtTheSourceLimit(t *testing.T) {
	f := seed(t, (&liveFeed{}).url(t))
	until := time.Now().Add(time.Hour)
	src := func(id int64, limit int) domain.Source {
		return domain.Source{Meta: domain.Meta{ID: id}, Name: "s", Limits: domain.SourceLimits{GrabsPerWindow: limit}}
	}
	limited, free := src(f.srcID, 2), src(f.srcID+1, 0)
	all := []found{{src: limited}, {src: limited}, {src: limited}, {src: limited}, {src: free}}
	pass := func(rank int, slot int64) mediafiles.Verdict {
		return mediafiles.Verdict{Passed: true, Rank: rank, SlotIDs: []int64{slot}}
	}
	vs := []mediafiles.Verdict{pass(1, 1), pass(2, 2), pass(3, 3), pass(4, 4), pass(5, 4)}
	vs[0].HoldUntil = &until
	picks := (&Searcher{Store: f.s}).pickShow(context.Background(), all, vs, time.Now())
	var got []int
	for _, p := range picks {
		got = append(got, p.idx)
	}
	if len(got) != 4 || got[0] != 0 || got[1] != 1 || got[2] != 2 || got[3] != 4 || !picks[0].held {
		t.Fatalf("picks %v, want the held one, two within the limit and the other Source's", got)
	}
	if vs[3].Outcome != "passed_over" || vs[3].Reasons[len(vs[3].Reasons)-1].Rule != "source_limit" {
		t.Fatalf("the one past the limit: %q %v", vs[3].Outcome, vs[3].Reasons)
	}
}
