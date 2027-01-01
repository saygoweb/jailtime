package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sgw/jailtime/internal/config"
	"github.com/sgw/jailtime/internal/watch"
)

// stubBackend runs start as its watch loop.
type stubBackend struct {
	watch.Backend
	start func(ctx context.Context) error
}

func (b stubBackend) Start(ctx context.Context, _ []watch.WatchSpec, _ watch.DrainFunc) error {
	return b.start(ctx)
}

func newStallManager(t *testing.T, start func(ctx context.Context) error) *Manager {
	t.Helper()
	m, err := NewManager(&config.Config{}, "")
	if err != nil {
		t.Fatal(err)
	}
	m.backend = stubBackend{Backend: m.backend, start: start}
	m.stallCheck = 10 * time.Millisecond
	m.stallLimit = 50 * time.Millisecond
	return m
}

func TestManagerReportsStuckWatchLoop(t *testing.T) {
	release := make(chan struct{})
	m := newStallManager(t, func(context.Context) error {
		<-release // ignores ctx, like a deadlocked loop
		return context.Canceled
	})
	stalled := make(chan struct{})
	m.OnStall = func() { close(stalled) }

	done := make(chan error, 1)
	go func() { done <- m.Run(context.Background()) }()
	select {
	case <-stalled:
	case <-time.After(5 * time.Second):
		t.Error("stuck watch loop not reported")
	}
	close(release)
	<-done
}

func TestManagerFailsWhenBackendStopsByItself(t *testing.T) {
	m := newStallManager(t, func(context.Context) error { return nil })
	if err := m.Run(context.Background()); err == nil {
		t.Fatal("want an error when the backend stops without being asked to")
	}
}

// TestManagerAllowsSlowOnRemove verifies that a synchronous on_remove action
// running longer than the stall limit, but within its timeout, is not a stall.
func TestManagerAllowsSlowOnRemove(t *testing.T) {
	dir := t.TempDir()
	list, ran := filepath.Join(dir, "list"), filepath.Join(dir, "ran")
	if err := os.WriteFile(list, []byte("192.0.2.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(&config.Config{
		Engine: config.EngineConfig{WatcherMode: "poll", TargetLatency: config.Duration{Duration: 20 * time.Millisecond}},
		Jails: []config.JailConfig{{
			Name: "j", Enabled: true, Files: []string{list}, WatchMode: "static",
			Filters:       []string{`^(?P<ip>\S+)$`},
			ActionTimeout: config.Duration{Duration: 20 * time.Second},
			Actions:       config.JailActions{OnRemove: []string{"sleep 1; touch " + ran}},
		}},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	m.stallCheck = 20 * time.Millisecond
	m.stallLimit = 400 * time.Millisecond
	stalled := make(chan struct{}, 1)
	m.OnStall = func() { stalled <- struct{}{} }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	defer func() { cancel(); <-done }()

	time.Sleep(200 * time.Millisecond)
	if err := os.WriteFile(list, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(ran); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("on_remove did not run")
		}
	}
	if len(stalled) != 0 {
		t.Fatal("slow on_remove reported as a stall")
	}
}
