package quota

import (
	"sync"
	"time"
)

// Limiter enforces a per-key requests-per-minute budget in process memory (V1 single instance).
type Limiter struct {
	mu   sync.Mutex
	wins map[string]*window
}

type window struct {
	start time.Time
	count int
}

func New() *Limiter {
	return &Limiter{wins: map[string]*window{}}
}

// Allow returns false when the key would exceed rpm within the current minute.
// rpm <= 0 means unlimited.
func (l *Limiter) Allow(keyID string, rpm int) (allowed bool, retryAfterSec int) {
	if rpm <= 0 || keyID == "" {
		return true, 0
	}
	now := time.Now().UTC()
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.wins[keyID]
	if w == nil || now.Sub(w.start) >= time.Minute {
		l.wins[keyID] = &window{start: now, count: 1}
		return true, 0
	}
	if w.count >= rpm {
		remain := time.Minute - now.Sub(w.start)
		sec := int(remain.Seconds()) + 1
		if sec < 1 {
			sec = 1
		}
		return false, sec
	}
	w.count++
	return true, 0
}

// Reset clears counters (tests).
func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wins = map[string]*window{}
}
