package watch

import (
	"context"
	"sync"
	"time"
)

// defaultHeartbeatInterval is how often an idle backend loop wakes to beat.
const defaultHeartbeatInterval = 15 * time.Second

// Heartbeat records progress of a backend loop so that a stuck loop can be
// detected. It is safe for concurrent use.
type Heartbeat struct {
	interval time.Duration // maximum time between beats of an idle loop

	mu        sync.Mutex
	count     uint64
	allowance time.Duration
}

func newHeartbeat() *Heartbeat {
	return &Heartbeat{interval: defaultHeartbeatInterval}
}

// Beat records progress.
func (h *Heartbeat) Beat() { h.BeatFor(0) }

// BeatFor records progress and allows the next step to take d longer than
// usual before the loop counts as stalled.
func (h *Heartbeat) BeatFor(d time.Duration) {
	h.mu.Lock()
	h.count++
	h.allowance = d
	h.mu.Unlock()
}

func (h *Heartbeat) state() (uint64, time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.count, h.allowance
}

// WaitStalled blocks until no beat has been recorded for limit plus any
// allowance, and returns true, or until ctx is done, and returns false.
//
// It counts checks rather than comparing clock times, so a suspended or paused
// machine does not look like a stall when it resumes.
func (h *Heartbeat) WaitStalled(ctx context.Context, check, limit time.Duration) bool {
	ticker := time.NewTicker(check)
	defer ticker.Stop()

	last, _ := h.state()
	var quiet time.Duration
	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			count, allowance := h.state()
			if count != last {
				last, quiet = count, 0
				continue
			}
			quiet += check
			if quiet >= limit+allowance {
				return ctx.Err() == nil
			}
		}
	}
}
