package migrate

import (
	"context"
	"errors"
)

// seasonStates is what the old app says of a show's seasons: the state per
// season number, of the plain copy and of the 4K one (5: it is there).
type seasonStates struct{ plain, fourK map[int]int64 }

func (st *seasonStates) add(m map[string]any) {
	if st.plain == nil {
		st.plain, st.fourK = map[int]int64{}, map[int]int64{}
	}
	n := smallInt(num(m["seasonNumber"]))
	st.plain[n], st.fourK[n] = num(m["status"]), num(m["status4k"])
}

// seasonsDone settles an approved or completed show request by the seasons it
// asked for. An approved one is finished when each is completed in the request
// or there in the show: Overseerr before 1.35 and Jellyseerr before 2.6 never
// complete a request, and an update leaves the old ones as they were. It is
// not when one is missing, even if the old app calls the show fully there: a
// season asked for just now is not in its list yet. Seerr since 3.2 completes
// such a request at once, so a completed one is finished only when its seasons
// are there or were (6 and 7: deleted since). One with no seasons left lost
// them when they were deleted, and waits for nothing.
func (rq *Request) seasonsDone(appDone bool, completed map[int]bool, there seasonStates) {
	if rq.Kind != "show" || rq.State != "approved" {
		return
	}
	states := there.plain
	if rq.FourK {
		states = there.fourK
	}
	all := true
	for _, n := range rq.Seasons {
		if states[n] == 5 || appDone && states[n] > 5 || !appDone && completed[n] {
			continue
		}
		all = false
		if len(states) > 0 {
			rq.Done = false
		}
	}
	rq.Done = rq.Done || all
}

// seasonsThere reads the season states per show (by media id) when a request
// needs them; the request list leaves them out. An app that stops answering
// fails the read, as for the other lists; one that can't give this list leaves
// the requests to decide alone, and a note says so.
func (r seerrReader) seasonsThere(ctx context.Context, src Source, reqs []map[string]any, s *Snapshot) (map[int64]seasonStates, error) {
	need := false
	for _, m := range reqs {
		st := num(m["status"])
		need = need || (st == 2 || st == 5) && len(list(m["seasons"])) > 0
	}
	if !need {
		return nil, nil
	}
	c, err := r.client(src)
	if err != nil {
		return nil, err
	}
	media, err := r.pages(ctx, c, "/api/v1/media", nil)
	if errors.Is(err, ErrUnreachable) || ctx.Err() != nil {
		return nil, ErrUnreachable
	}
	if err != nil {
		s.Notes = append(s.Notes, "the app did not hand out the seasons of its shows; check which show requests came over as done")
		return nil, nil
	}
	out := map[int64]seasonStates{}
	for _, m := range media {
		var st seasonStates
		for _, se := range list(m["seasons"]) {
			st.add(obj(se))
		}
		out[num(m["id"])] = st
	}
	return out, nil
}
