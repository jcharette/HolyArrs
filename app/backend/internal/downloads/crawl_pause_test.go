package downloads

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const crawlSize = 10 << 30

// crawlingDownload is a torrent under a rule of 100 KB/s over one hour, whose
// Manager pauses its clocks as in production.
func crawlingDownload(t *testing.T) (*world, *Manager, int64, *seedEngine) {
	t.Helper()
	w, m, id, eng := deadDownload(t, Job{Detail: "downloading", Size: crawlSize, Progress: 0.1},
		setRule(SettingCrawlKBps, "100"), setRule(SettingCrawlHours, "1"))
	m.ClockGuard = true
	m.deadRule(context.Background()) // first look: the window starts
	return w, m, id, eng
}

// crawlFor looks once a minute for span while the torrent moves at kbps.
func crawlFor(w *world, m *Manager, eng *seedEngine, span time.Duration, kbps float64) {
	for n := time.Duration(0); n < span; n += time.Minute {
		w.advance(time.Minute)
		eng.jobs[0].Progress += kbps * 1024 * 60 / crawlSize
		m.deadRule(context.Background())
	}
}

func notFailed(t *testing.T, w *world, id int64, when string) {
	t.Helper()
	if d := w.download(t, id); d.State == "failed" {
		t.Fatalf("failed %s: %v", when, *d.StateReason)
	}
}

// A torrent that really is slow fails after the hour that was set.
func TestCrawlSlowTorrentFailsOnTime(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	crawlFor(w, m, eng, 59*time.Minute, 50)
	notFailed(t, w, id, "too early")
	crawlFor(w, m, eng, time.Minute, 50)
	wantFailedPath(t, w, id, "slower than 100 KB/s for 1 hour", false)
}

// Every download on the Downloader stopped together (a VPN that died): the
// window starts over once the torrent moves again.
func TestCrawlStuckDownloaderDoesNotCount(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	crawlFor(w, m, eng, 30*time.Minute, 500)
	w.exec(t, "UPDATE downloads SET state = 'stalled', state_reason = '"+StuckReason+"'")
	crawlFor(w, m, eng, 10*time.Hour, 0)
	w.exec(t, "UPDATE downloads SET state = 'downloading', state_reason = NULL")
	crawlFor(w, m, eng, 59*time.Minute, 500)
	notFailed(t, w, id, "after the outage")
	// Slow from here on, it still fails.
	crawlFor(w, m, eng, 2*time.Hour, 50)
	wantFailedPath(t, w, id, "slower than 100 KB/s", false)
}

// The computer slept: the gap and the minutes to find peers again do not
// count, while the slow time before it still does.
func TestCrawlSleepDoesNotCount(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	crawlFor(w, m, eng, 40*time.Minute, 500)
	w.advance(8 * time.Hour)
	m.deadRule(context.Background())
	notFailed(t, w, id, "right after the sleep")
	crawlFor(w, m, eng, 31*time.Minute, 500)
	notFailed(t, w, id, "at a good speed")
}

func TestCrawlSlowTorrentStillFailsAfterSleep(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	crawlFor(w, m, eng, 40*time.Minute, 50)
	w.advance(8 * time.Hour)
	m.deadRule(context.Background())
	crawlFor(w, m, eng, 29*time.Minute, 50)
	notFailed(t, w, id, "before a full hour was seen")
	crawlFor(w, m, eng, time.Minute, 50)
	wantFailedPath(t, w, id, "slower than 100 KB/s for 1 hour", false)
}

// A look that comes a little late is normal time.
func TestCrawlLateLookStillCounts(t *testing.T) {
	w, m, id, _ := crawlingDownload(t)
	for range 20 {
		w.advance(3 * time.Minute)
		m.deadRule(context.Background())
	}
	wantFailedPath(t, w, id, "slower than 100 KB/s for 1 hour", false)
}

// The clock was set back: the window starts over instead of waiting for the
// old time to come round again.
func TestCrawlClockSetBack(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	w.advance(-24 * time.Hour)
	m.deadRule(context.Background())
	crawlFor(w, m, eng, 69*time.Minute, 50)
	notFailed(t, w, id, "too early")
	crawlFor(w, m, eng, time.Minute, 50)
	wantFailedPath(t, w, id, "slower than 100 KB/s for 1 hour", false)
}

// A Downloader that could not be reached starts the window over.
func TestCrawlUnreachableDownloaderDoesNotCount(t *testing.T) {
	w, m, id, eng := crawlingDownload(t)
	m.Engine = func(domain.Downloader) (Engine, error) { return nil, errors.New("refused") }
	m.Forget(w.download(t, id).DownloaderID)
	crawlFor(w, m, eng, 5*time.Hour, 0)
	m.Engine = func(domain.Downloader) (Engine, error) { return eng, nil }
	m.Forget(w.download(t, id).DownloaderID)
	crawlFor(w, m, eng, 59*time.Minute, 50)
	notFailed(t, w, id, "after the Downloader came back")
}
