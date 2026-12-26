package downloads

import (
	"context"
	"testing"
	"time"
)

// metadataDownload is a torrent waiting for its file list under a rule of 30
// minutes, on a Manager that pauses its clocks as in production.
func metadataDownload(t *testing.T) (*world, *Manager, int64) {
	t.Helper()
	w, m := setup(t)
	letChange(t, m)
	m.ClockGuard = true
	id := grabbed(t, w, m)
	if err := execSQL(w, setRule(SettingDeadMetadata, "30")); err != nil {
		t.Fatal(err)
	}
	w.fake.set(hash, map[string]any{"name": hash, "category": "holyarrs", "progress": 0.0, "state": "metaDL", "size": 0, "total_size": 0})
	return w, m, id
}

// round is one turn of Run: the health check, the dead torrent rule, the sync.
func round(w *world, m *Manager) {
	ctx := context.Background()
	m.CheckAll(ctx)
	m.tidy(ctx)
	_, _ = m.SyncOnce(ctx)
}

func rounds(w *world, m *Manager, span time.Duration) {
	for n := time.Duration(0); n < span; n += time.Minute {
		w.advance(time.Minute)
		round(w, m)
	}
}

// A torrent that had waited a few minutes for its file list does not fail
// because the computer, HolyArrs or the Downloader was away.
func TestDeadRuleMetadataBreakDoesNotCount(t *testing.T) {
	for name, away := range map[string]func(*world, *Manager){
		"computer slept": func(w *world, _ *Manager) { w.advance(8 * time.Hour) },
		"HolyArrs was off": func(w *world, m *Manager) {
			m.mu.Lock()
			m.polls, m.crawl = nil, nil
			m.mu.Unlock()
			w.advance(8 * time.Hour)
		},
		"Downloader was off": func(w *world, m *Manager) {
			w.fake.refuse = true
			rounds(w, m, 2*time.Hour)
			w.fake.refuse = false
			w.advance(time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, m, id := metadataDownload(t)
			round(w, m)
			rounds(w, m, 5*time.Minute)
			away(w, m)
			round(w, m)
			notFailed(t, w, id, "right after the break")
			rounds(w, m, 30*time.Minute)
			notFailed(t, w, id, "before 30 minutes counted")
			// Still waiting: it fails once the minutes that count are full.
			rounds(w, m, 15*time.Minute)
			wantFailedPath(t, w, id, "metadata", true)
		})
	}
}
