package hooks

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// streamLife is how long a media stream link works.
const streamLife = 10 * time.Minute

type stream struct {
	plugin, ref string // ref: a file id for media, a page id for pages
	until       time.Time
	// person is the only one a media link plays for; 0 is anyone signed in.
	person int64
	// viewer is who opened a page, read again for each of its files.
	viewer func() (webserver.Caller, bool)
}

// streams are the signed, short-lived media links handed to plugins. A link
// names a file by a random token, never by its path.
type streams struct {
	mu  sync.Mutex
	m   map[string]stream
	now func() time.Time
}

func newStreams() *streams { return &streams{m: map[string]stream{}, now: time.Now} }

func (s *streams) issue(plugin, ref string) (string, time.Time) {
	return s.add(stream{plugin: plugin, ref: ref})
}

func (s *streams) add(v stream) (string, time.Time) {
	tok := "hms_" + rand.Text()
	v.until = s.now().Add(streamLife)
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, old := range s.m {
		if s.now().After(old.until) {
			delete(s.m, k)
		}
	}
	s.m[tok] = v
	return tok, v.until
}

// open is what a live token names.
func (s *streams) open(tok string) (stream, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[tok]
	if !ok || s.now().After(v.until) {
		delete(s.m, tok)
		return stream{}, false
	}
	return v, true
}

// drop ends every link of plugin.
func (s *streams) drop(plugin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.m {
		if v.plugin == plugin {
			delete(s.m, k)
		}
	}
}
