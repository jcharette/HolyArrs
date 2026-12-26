package downloads

import "time"

// restartGrace is how long a download's stall clock stays held after its
// Downloader comes back or HolyArrs starts: the client is still checking its
// files and finding peers, so a quiet torrent then is not a dead one.
const restartGrace = 10 * time.Minute

// stallPause says how to move one Downloader's stall clocks this sync, so time
// that says nothing about a torrent does not count against it: the Downloader
// was unreachable, HolyArrs or the computer was away (sleep, a clock jump), or
// everything has just started again.
type stallPause struct {
	// span is the time between the last sync that read this Downloader and this
	// one, which the clocks skip.
	span time.Duration
	// grace holds the clocks that much longer from now.
	grace time.Duration
	// restart means the time away is unknown (HolyArrs just started), so the
	// clocks start over from now.
	restart bool
}

func (p stallPause) on() bool { return p.span > 0 || p.grace > 0 || p.restart }

// shift is the new time a stall clock last moved, given the old one. A clock
// that never ran (nil) has nothing to move.
func (p stallPause) shift(last, now time.Time) time.Time {
	if p.restart {
		return now.Add(p.grace)
	}
	moved := last.Add(p.span)
	if moved.After(now) {
		moved = now
	}
	return moved.Add(p.grace)
}

// pollMark is what the stall clocks remember of one Downloader.
type pollMark struct {
	lastRead time.Time
	down     bool
}

// markDown notes that a read of the Downloader failed: when one works again,
// the clocks skip the time between.
func (m *Manager) markDown(id int64) {
	if !m.ClockGuard {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.polls == nil {
		m.polls = map[int64]pollMark{}
	}
	p := m.polls[id]
	p.down = true
	m.polls[id] = p
}

// clockPause records a good read of the Downloader and says what its stall
// clocks skip. Three things pause them: a read that failed since the last good
// one, a gap between good reads longer than three idle intervals (the computer
// slept, the clock jumped, or HolyArrs was down), and HolyArrs's own first read.
func (m *Manager) clockPause(id int64, now time.Time) stallPause {
	if !m.ClockGuard {
		return stallPause{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.polls == nil {
		m.polls = map[int64]pollMark{}
	}
	p := m.polls[id]
	m.polls[id] = pollMark{lastRead: now}
	return m.pauseSince(p, now)
}

// clockBehind reports whether the next good read of the Downloader moves its
// stall clocks: until then they still hold time that does not count.
func (m *Manager) clockBehind(id int64, now time.Time) bool {
	if !m.ClockGuard {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pauseSince(m.polls[id], now).on()
}

// pauseSince says what the stall clocks skip at now, given the last read p.
func (m *Manager) pauseSince(p pollMark, now time.Time) stallPause {
	if p.lastRead.IsZero() {
		return stallPause{restart: true, grace: restartGrace}
	}
	span := now.Sub(p.lastRead)
	if span < 0 {
		// The clock went back: nothing between counts.
		return stallPause{span: 0, grace: restartGrace, restart: true}
	}
	if p.down || span > 3*m.Interval(0) {
		return stallPause{span: span, grace: restartGrace}
	}
	return stallPause{}
}
