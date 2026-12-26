package requests

import (
	"context"
	"log"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediaservers"
)

// getsBoth says the owner gave this person both copies of kind ("movie" or
// "show") and the 4K copy is set up. A read that fails counts as no, so a
// request never waits on it.
func (s *Service) getsBoth(ctx context.Context, userID int64, kind string) bool {
	if userID == 0 || (kind != "movie" && kind != "show") {
		return false
	}
	q, err := ReadPersonQualities(ctx, s.Store.Read(), userID)
	if err == nil && (kind == "movie" && q.MovieBoth || kind == "show" && q.ShowBoth) {
		var ok bool
		if ok, err = FourKReady(ctx, s.Store.Read(), kind); err == nil {
			return ok
		}
	}
	if err != nil {
		log.Printf("asks: both copies for user %d: %v", userID, err)
	}
	return false
}

// askGetsBoth says anyone on the request gets both copies.
func (s *Service) askGetsBoth(ctx context.Context, askID int64, kind string) bool {
	people, err := s.people(ctx, askID)
	if err != nil {
		log.Printf("asks: both copies of ask %d: %v", askID, err)
	}
	return slices.ContainsFunc(people, func(p person) bool { return s.getsBoth(ctx, p.ID, kind) })
}

// serverHasPlain says c is the plain copy and a media server library counted
// as owned already holds the title: that copy is not fetched again.
func (s *Service) serverHasPlain(ctx context.Context, a domain.Ask, c AlsoCopy) bool {
	if c.Quality == QualityFourK {
		return false
	}
	on, err := mediaservers.OwnedOn(ctx, s.Store.Read(), a.Kind, a.SourceIDs)
	return err == nil && len(on) > 0
}

// otherCopy is the second copy that goes with an approval on line want.
func otherCopy(want string) AlsoCopy {
	if want == QualityFourK {
		return AlsoCopy{Quality: QualityStandard}
	}
	return AlsoCopy{Quality: QualityFourK}
}

// fourKInstead is the 4K line when p gets both copies and the Library has
// a's title without its 4K copy (tid is its Library id, 0 when only a
// server holds it), so their plain request fetches that instead of being
// told the title is there. p comes back allowed to have it, and marked as
// switched: the anime check asks the metadata server, whose answer can
// change, and a second look could send the request back and forth.
func (s *Service) fourKInstead(ctx context.Context, p Person, tid int64, a domain.Ask, q QualityLine) (Person, QualityLine, bool) {
	if q.ID == QualityFourK || !s.getsBoth(ctx, p.UserID, a.Kind) {
		return p, q, false
	}
	if has, err := HasFourK(ctx, s.Store.Read(), tid); err != nil || has {
		return p, q, false
	}
	l, err := builtInLine(ctx, s.Store.Read(), a.Kind, true)
	if err == nil {
		// Anime whose anime 4K rule is Never gets no 4K copy, so this
		// stays a plain request.
		l, err = s.animeLine(ctx, a, l)
	}
	if err != nil {
		log.Printf("asks: both copies of title %d: %v", tid, err)
		return p, q, false
	}
	if l.ID != QualityFourK {
		return p, q, false
	}
	// Approved straight away whenever their plain request would be.
	p.NoFourK, p.AutoApproveFourK, p.switched = false, true, true
	return p, l, true
}

// addBoth adds the second copy of an approved request.
func (s *Service) addBoth(ctx context.Context, a domain.Ask, c AlsoCopy, by Person) {
	if !s.addAlso(ctx, a, []AlsoCopy{c}, by) {
		log.Printf("asks: ask %d was approved without its %s copy", a.ID, c.Quality)
	}
}

// joinBoth adds the second copy for someone who joined a request that was
// already approved, and searches a show for it now.
func (s *Service) joinBoth(ctx context.Context, a domain.Ask, p Person) {
	if a.State != domain.AskApproved || a.TitleID == nil || !s.getsBoth(ctx, p.UserID, a.Kind) {
		return
	}
	s.addBoth(ctx, a, otherCopy(a.Quality), p)
	set, err := ReadSettings(ctx, s.Store.Read())
	if err == nil && set.SearchOnApprove && a.Kind == "show" && s.Library.Queue != nil {
		err = s.Library.ScanThenSearch(ctx, *a.TitleID, p.actor())
	}
	if err != nil {
		log.Printf("asks: search for ask %d: %v", a.ID, err)
	}
}
