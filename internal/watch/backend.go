package watch

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// EventKind distinguishes how a line was produced.
type EventKind int

const (
	// EventTail is the default: a new line appended to a file being tailed.
	EventTail EventKind = iota
	// EventAdded indicates a line (IP/CIDR) appeared in a static file.
	EventAdded
	// EventRemoved indicates a line (IP/CIDR) was removed from a static file.
	EventRemoved
)

// Event represents a new log line read from a watched file.
type Event struct {
	JailName string
	FilePath string
	Offset   int64
	Line     string
	Time     time.Time
	Kind     EventKind
}

// RawLine is a single log line read from a file, annotated with all
// jail names that have an interest in this file. It is the unit emitted
// by backends to the engine.
type RawLine struct {
	FilePath  string
	Line      string
	Jails     []string
	EnqueueAt time.Time
	Kind      EventKind
}

// WatchSpec defines what a jail wants to watch.
type WatchSpec struct {
	JailName     string
	Globs        []string
	ExcludeGlobs []string
	WatchMode    string // "tail" or "static"
	ReadFromEnd  bool
}

// DrainFunc is called synchronously by the backend during each drain cycle.
// lines contains all new RawLines from dirty files since the last drain.
// It runs in the backend goroutine — implementations must not block.
type DrainFunc func(ctx context.Context, lines []RawLine)

// Backend is the abstraction for file watching implementations.
type Backend interface {
	Name() string
	// Start begins watching. It blocks until ctx is cancelled or an error occurs.
	// It calls drain synchronously with batches of new lines.
	Start(ctx context.Context, specs []WatchSpec, drain DrainFunc) error
	// UpdateSpecs replaces the set of watch specs. New jails are picked up on
	// the next rescan/poll cycle; removed jails stop generating events.
	UpdateSpecs(specs []WatchSpec)
	// SetInterval updates the drain/poll interval at runtime. The change takes
	// effect on the next tick or drain-timer arm.
	SetInterval(d time.Duration)
	// Heartbeat returns the heartbeat that the running loop beats on every
	// pass, including when idle.
	Heartbeat() *Heartbeat
}

// debugRateLimiter allows at most maxPerSec log entries per second.
type debugRateLimiter struct {
	mu          sync.Mutex
	windowStart time.Time
	count       int
	maxPerSec   int
	now         func() time.Time
}

func newDebugRateLimiter(maxPerSec int) *debugRateLimiter {
	return &debugRateLimiter{maxPerSec: maxPerSec, now: time.Now}
}

func (r *debugRateLimiter) Allow() bool {
	t := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.windowStart.IsZero() || t.Sub(r.windowStart) >= time.Second {
		r.windowStart = t
		r.count = 0
	}
	if r.count < r.maxPerSec {
		r.count++
		return true
	}
	return false
}

// NewAuto selects the best available backend based on mode.
//
// Accepted modes:
//   - "poll":                use the filesystem-polling backend.
//   - "auto", "fsnotify",
//     "inotify", "os":       use the fsnotify backend (inotify on Linux),
//     with automatic fallback to poll if fsnotify is unavailable.
//
// The selected backend is logged at Info level. For fsnotify/inotify modes,
// the actual backend in use (fsnotify vs poll fallback) is also logged when
// Start() is called.
func NewAuto(mode string, interval time.Duration) Backend {
	switch mode {
	case "poll":
		slog.Info("watch backend selected", "requested_mode", mode, "backend", "poll")
		return NewPollBackend(interval)
	default: // "auto", "fsnotify", "inotify", "os"
		// "inotify" and "os" are aliases for the fsnotify backend, which uses
		// the kernel inotify API on Linux.
		slog.Info("watch backend selected", "requested_mode", mode, "backend", "fsnotify")
		return NewFsnotifyBackend(interval)
	}
}
