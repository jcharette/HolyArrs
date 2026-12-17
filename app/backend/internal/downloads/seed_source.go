package downloads

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// Seed goals per Source: a torrent seeds to the goal of the Source its
// Release came from, as the arr apps do with an indexer's seed ratio and time.
// A Source with no goal leaves the Downloader's goal, then the client's stop.

// sourceSeedGoal is the goal d gets from its Source, or nil when the Source
// sets none or is gone. Whole-season and discography packs use the pack
// minutes when the Source has them.
func sourceSeedGoal(ctx context.Context, db database.Querier, d domain.Download) *domain.SeedGoal {
	if d.ReleaseID == nil {
		return nil
	}
	var rel domain.Release
	var src domain.Source
	if database.Get(ctx, db, "releases", *d.ReleaseID, &rel) != nil || database.Get(ctx, db, "sources", rel.SourceID, &src) != nil {
		return nil
	}
	return goalOf(src.Limits.SeedGoal, releaseIsPack(rel))
}

func goalOf(g *domain.SourceSeedGoal, pack bool) *domain.SeedGoal {
	if g == nil || g.Ratio == nil && g.Minutes == nil && g.PackMinutes == nil {
		return nil
	}
	out := domain.SeedGoal{Ratio: g.Ratio, Minutes: g.Minutes}
	if pack && g.PackMinutes != nil {
		out.Minutes = g.PackMinutes
	}
	return &out
}

// releaseIsPack reads the stored name parse; a Release without one is parsed again.
func releaseIsPack(rel domain.Release) bool {
	kind := ""
	if k, ok := rel.Parsed["kind"].(map[string]any); ok {
		kind, _ = k["value"].(string)
	} else {
		kind = releasename.Parse(rel.Name, releasename.Hints{}).Kind.Value
	}
	switch kind {
	case releasename.KindSeasonPack, releasename.KindMultiSeason, releasename.KindComplete, releasename.KindDiscography:
		return true
	}
	return false
}

// seedRatioSetter sets a torrent's per-torrent ratio limit (Transmission).
type seedRatioSetter interface {
	setSeedRatio(ctx context.Context, id string, ratio float64) error
}

// pushSeedGoal hands a new torrent its Source's goal, so the client stops
// seeding there. qBittorrent takes ratio and seeding time; Transmission takes ratio.
func (m *Manager) pushSeedGoal(ctx context.Context, dr domain.Downloader, d domain.Download) {
	if (dr.Adapter != "qbittorrent" && dr.Adapter != "transmission") || d.ExternalID == "" || readOnlyFor(dr) {
		return
	}
	g := sourceSeedGoal(ctx, m.Store.Read(), d)
	if g == nil {
		return
	}
	var err error
	if dr.Adapter == "transmission" {
		if g.Ratio == nil {
			return
		}
		err = m.ControlEngine(ctx, dr, func(e Engine) error {
			sr, ok := e.(seedRatioSetter)
			if !ok {
				return nil
			}
			return sr.setSeedRatio(ctx, d.ExternalID, *g.Ratio)
		})
	} else {
		l := ShareLimits{Ratio: -2, SeedingMinutes: -2, InactiveMinutes: -2}
		if g.Ratio != nil {
			l.Ratio = *g.Ratio
		}
		if g.Minutes != nil {
			l.SeedingMinutes = int64(*g.Minutes)
		}
		// ControlEngine reaches the client itself under the outbound guard, as
		// the share-limits route does; the guard alone has no SetShareLimits.
		err = m.ControlEngine(ctx, dr, func(e Engine) error {
			sl, ok := e.(ShareLimiter)
			if !ok {
				return nil
			}
			return sl.SetShareLimits(ctx, []string{d.ExternalID}, l)
		})
	}
	if err != nil {
		m.event(ctx, &d, "download_seed_goal", "Could not set the Source's seed goal in "+dr.Name+": "+firstLine(err.Error()))
	}
}

// globalShareReader reads a client's own share limits (qBittorrent).
type globalShareReader interface {
	globalShareLimits(ctx context.Context) (qbitGlobalLimits, error)
}

// globalLimitsOf reads dr's own share limits, nil when they cannot be read.
func (m *Manager) globalLimitsOf(ctx context.Context, dr domain.Downloader) *qbitGlobalLimits {
	var out *qbitGlobalLimits
	_ = m.ControlEngine(ctx, dr, func(e Engine) error {
		r, ok := e.(globalShareReader)
		if !ok {
			return nil
		}
		g, err := r.globalShareLimits(ctx)
		if err == nil {
			out = &g
		}
		return err
	})
	return out
}

// qbitGlobalLimits are qBittorrent's own share limits; -1 means off.
type qbitGlobalLimits struct {
	ratio            float64
	seedMin, idleMin int64
}

// globalShareLimits reads qBittorrent's own share limits.
func (q *Qbittorrent) globalShareLimits(ctx context.Context) (qbitGlobalLimits, error) {
	out := qbitGlobalLimits{-1, -1, -1}
	b, err := q.call(ctx, http.MethodGet, "app/preferences", nil)
	if err != nil {
		return out, err
	}
	var p struct {
		RatioOn bool    `json:"max_ratio_enabled"`
		Ratio   float64 `json:"max_ratio"`
		SeedOn  bool    `json:"max_seeding_time_enabled"`
		Seed    int64   `json:"max_seeding_time"`
		IdleOn  bool    `json:"max_inactive_seeding_time_enabled"`
		Idle    int64   `json:"max_inactive_seeding_time"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return out, err
	}
	if p.RatioOn && p.Ratio >= 0 {
		out.ratio = p.Ratio
	}
	if p.SeedOn && p.Seed >= 0 {
		out.seedMin = p.Seed
	}
	if p.IdleOn && p.Idle >= 0 {
		out.idleMin = p.Idle
	}
	return out, nil
}

// qbitLimitMet says whether a stopped qBittorrent torrent hit one of its
// share limits (its own, or qBittorrent's when it uses those), as Sonarr
// checks before removing. ok is false when that cannot be told: the caller
// then keeps today's "the client stopped it" rule.
func qbitLimitMet(j Job, g *qbitGlobalLimits, now time.Time) (met, ok bool) {
	if j.Limits == nil || g == nil {
		return false, false
	}
	pick := func(own float64, global float64) float64 {
		if own == -2 {
			return global
		}
		return own
	}
	ratio := pick(j.Limits.Ratio, g.ratio)
	seed := pick(float64(j.Limits.SeedingMinutes), float64(g.seedMin))
	idle := pick(float64(j.Limits.InactiveMinutes), float64(g.idleMin))
	if ratio >= 0 && j.Ratio >= ratio {
		return true, true
	}
	if seed >= 0 && float64(j.SeedingTime) >= seed*60 {
		return true, true
	}
	if idle >= 0 {
		if j.LastActivity <= 0 {
			return false, false
		}
		if float64(now.Unix()-j.LastActivity) >= idle*60 {
			return true, true
		}
	}
	return false, true
}

// The real qBittorrent and Transmission clients take the goal.
var (
	_ ShareLimiter      = (*Qbittorrent)(nil)
	_ globalShareReader = (*Qbittorrent)(nil)
	_ seedRatioSetter   = (*Transmission)(nil)
)
