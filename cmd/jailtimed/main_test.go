package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets tests re-run this binary as the daemon or as a stalled one.
func TestMain(m *testing.M) {
	switch os.Getenv("JAILTIMED_TEST_MODE") {
	case "stall":
		exitOnStall()
	case "daemon":
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runSelf re-runs the test binary and requires it to exit with status 1.
func runSelf(t *testing.T, mode string, args ...string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "JAILTIMED_TEST_MODE="+mode)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	err := cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("want exit status 1, got %v\n%s", err, out.String())
	}
	return out.String()
}

func TestExitOnStall(t *testing.T) {
	out := runSelf(t, "stall")
	for _, want := range []string{"log watcher is stuck", "goroutine "} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// TestExitsWhenEngineFails verifies that the daemon does not stay up with only
// its control socket when the engine cannot run.
func TestExitsWhenEngineFails(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "jail.yaml")
	yaml := `version: 1
control:
  socket: ` + filepath.Join(dir, "s.sock") + `
actions:
  on_start: ["false"]
jails:
  - name: j
    enabled: true
    files: ["` + filepath.Join(dir, "*.log") + `"]
    filters: ['(?P<ip>\S+)']
    actions:
      on_add: ["true"]
    hit_count: 1
    find_time: 1m
    jail_time: 1m
    net_type: IP
`
	if err := os.WriteFile(cfg, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := runSelf(t, "daemon", "--config", cfg); !strings.Contains(out, "global on_start") {
		t.Errorf("unexpected failure:\n%s", out)
	}
}
