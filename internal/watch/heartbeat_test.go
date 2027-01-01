package watch

import (
	"context"
	"testing"
	"time"
)

func TestHeartbeatStall(t *testing.T) {
	const check, limit = 10 * time.Millisecond, 100 * time.Millisecond

	t.Run("no beats", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if !newHeartbeat().WaitStalled(ctx, check, limit) {
			t.Fatal("stall not detected")
		}
	})

	t.Run("allowance", func(t *testing.T) {
		h := newHeartbeat()
		h.BeatFor(time.Hour)
		ctx, cancel := context.WithTimeout(context.Background(), 5*limit)
		defer cancel()
		if h.WaitStalled(ctx, check, limit) {
			t.Fatal("stall reported within the allowance")
		}
	})
}

// TestBackendsBeatWhileIdle verifies that an idle backend is not mistaken for a
// stuck one.
func TestBackendsBeatWhileIdle(t *testing.T) {
	const check, limit = 50 * time.Millisecond, 500 * time.Millisecond

	// An hour-long interval means only the heartbeat ticker can wake the loop.
	for _, b := range []Backend{NewFsnotifyBackend(time.Hour), NewPollBackend(time.Hour)} {
		t.Run(b.Name(), func(t *testing.T) {
			b.Heartbeat().interval = 10 * time.Millisecond
			_, cancel := startBackendDrain(t, b, nil)
			defer cancel()
			ctx, stop := context.WithTimeout(context.Background(), 3*limit)
			defer stop()
			if b.Heartbeat().WaitStalled(ctx, check, limit) {
				t.Fatal("idle backend reported as stalled")
			}
		})
	}
}
