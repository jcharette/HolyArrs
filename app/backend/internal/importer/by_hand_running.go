package importer

import "sync/atomic"

var byHand atomic.Int32

// ByHandRunning counts the imports a person or a watched folder started that
// place files right now or wait for their turn to. They have no Job, so
// nothing in the database says it.
func ByHandRunning() int { return int(byHand.Load()) }

// byHandStarts counts one more until the returned func is called.
func byHandStarts() func() {
	byHand.Add(1)
	return func() { byHand.Add(-1) }
}
