package mcpserver

import (
	"sync"
	"time"
)

// seenEvery is how often at most the server writes that an agent was seen.
const seenEvery = time.Minute

// seenGate keeps when the server last wrote that an agent was seen.
type seenGate struct {
	mu   sync.Mutex
	last time.Time
}

// due reports whether a minute has passed since the last write (and takes now as the last).
func (g *seenGate) due(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.last.IsZero() && now.Sub(g.last) < seenEvery && !now.Before(g.last) {
		return false
	}
	g.last = now
	return true
}

// markSeen writes that an agent was seen now, at most once a minute (Server.Seen). A failure
// to write changes nothing of the call: the time only tells the screens an agent is there.
func (s *Server) markSeen() {
	if s.Seen == nil {
		return
	}
	now := s.Now()
	if s.seen.due(now) {
		_ = s.Seen(now)
	}
}
