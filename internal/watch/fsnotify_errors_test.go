package watch

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// TestFsnotifyBackendRotationBurstDoesNotDeadlock rotates many files at once,
// deleting each rotated file straight away. The kernel drops the watch on
// deletion, so fsnotify's own inotify_rm_watch fails and it sends an error
// while holding its internal mutex. If nothing receives that error while the
// backend loop is inside watcher.Add, both goroutines block forever.
func TestFsnotifyBackendRotationBurstDoesNotDeadlock(t *testing.T) {
	const files, rounds = 100, 20
	dir := t.TempDir()
	path := func(i int) string { return filepath.Join(dir, fmt.Sprintf("app%d.log", i)) }
	for i := 0; i < files; i++ {
		if err := os.WriteFile(path(i), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, cancel := startBackendDrain(t, NewFsnotifyBackend(10*time.Millisecond), []WatchSpec{{
		JailName: "j", Globs: []string{filepath.Join(dir, "*.log")}, WatchMode: "tail",
	}})
	defer cancel()
	time.Sleep(200 * time.Millisecond)

	for r := 0; r < rounds; r++ {
		for i := 0; i < files; i++ {
			p := path(i)
			if err := os.Rename(p, p+".1"); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(p + ".1"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	f, err := os.OpenFile(path(0), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("after rotation\n"); err != nil {
		t.Fatal(err)
	}
	if _, ok := waitEvent(out, 10*time.Second); !ok {
		t.Fatal("no line delivered after rotation burst: backend is stalled")
	}
}

// TestReceiveWatcherErrorsSignalsOverflow verifies that only overflows request a
// re-check, and that repeated overflows never block the receiver.
func TestReceiveWatcherErrorsSignalsOverflow(t *testing.T) {
	errs := make(chan error)
	overflow := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		receiveWatcherErrors(errs, overflow)
		close(done)
	}()
	send := func(err error) {
		t.Helper()
		select {
		case errs <- err:
		case <-time.After(2 * time.Second):
			t.Fatal("receiver blocked")
		}
	}

	send(os.ErrInvalid)
	send(os.ErrInvalid) // the first has been fully handled once this is received
	if len(overflow) != 0 {
		t.Fatal("ordinary error requested a re-check")
	}
	for i := 0; i < 3; i++ {
		send(fsnotify.ErrEventOverflow)
	}
	close(errs)
	<-done
	if len(overflow) != 1 {
		t.Fatalf("want 1 pending re-check, got %d", len(overflow))
	}
}
