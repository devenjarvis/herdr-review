package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/herdr-planeditor/internal/plan"
)

// fakeHerdr installs a stub `herdr` binary on HERDR_BIN_PATH that answers
// `agent list` with a single sibling agent and logs every invocation's argv to a
// file. It returns the log path.
func fakeHerdr(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "herdr")
	log := filepath.Join(dir, "calls.log")
	script := `#!/usr/bin/env bash
echo "$@" >> "` + log + `"
if [ "$1" = "agent" ] && [ "$2" = "list" ]; then
  echo '{"result":{"agents":[{"agent":"claude","agent_status":"working","pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1"}]}}'
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", bin)
	// Our own pane is p9 (not the sibling p1), tab w1:t1, workspace w1.
	t.Setenv("HERDR_TAB_ID", "w1:t1")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")
	t.Setenv("HERDR_PANE_ID", "w1:p9")
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", "")
	return log
}

func TestRunEndToEnd(t *testing.T) {
	log := fakeHerdr(t)
	wt := t.TempDir()
	pl := plan.New(wt)

	// The "agent" writes the plan shortly after being prompted.
	go func() {
		time.Sleep(15 * time.Millisecond)
		_ = pl.Write("# Goal\n\nplanned\n")
	}()

	var out bytes.Buffer
	if err := run([]string{wt, "add a widget"}, &out); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out.String(), pl.Path()) {
		t.Errorf("stdout = %q, want it to name the plan path", out.String())
	}

	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	got := string(calls)
	// It must have listed agents, sent the instruction text, and submitted Enter
	// to the resolved sibling pane w1:p1.
	for _, want := range []string{"agent list", "pane send-text w1:p1", "pane send-keys w1:p1 Enter"} {
		if !strings.Contains(got, want) {
			t.Errorf("herdr calls missing %q; got:\n%s", want, got)
		}
	}
}

func TestWaitForStablePlanSettles(t *testing.T) {
	wt := t.TempDir()
	pl := plan.New(wt)

	// Write the plan shortly after the wait starts, then leave it alone so it
	// settles. waitForStablePlan should return true once the settle window passes.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(15 * time.Millisecond)
		if err := pl.Write("# Goal\n\ndone\n"); err != nil {
			t.Errorf("write: %v", err)
		}
	}()

	start := time.Now()
	ok := waitForStablePlan(pl, 5*time.Millisecond, 30*time.Millisecond, 2*time.Second)
	wg.Wait()

	if !ok {
		t.Fatal("expected the plan to settle")
	}
	// It must not report done before the file was even written.
	if time.Since(start) < 15*time.Millisecond {
		t.Error("returned before the plan was written")
	}
}

func TestWaitForStablePlanResetsOnOngoingWrites(t *testing.T) {
	wt := t.TempDir()
	pl := plan.New(wt)

	// Keep rewriting the file (changing size) past what a too-eager settle would
	// accept, then stop. The wait must not return until writes actually cease.
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		body := "# Goal\n"
		for i := 0; i < 8; i++ {
			body += "x"
			_ = pl.Write(body)
			time.Sleep(10 * time.Millisecond)
		}
		close(done)
	}()

	ok := waitForStablePlan(pl, 5*time.Millisecond, 40*time.Millisecond, 3*time.Second)
	wg.Wait()

	if !ok {
		t.Fatal("expected the plan to settle after writes stopped")
	}
	select {
	case <-done:
	default:
		t.Error("settled before the writer finished")
	}
}

func TestWaitForStablePlanTimesOut(t *testing.T) {
	wt := t.TempDir()
	pl := plan.New(wt) // no file is ever written
	if waitForStablePlan(pl, 5*time.Millisecond, 20*time.Millisecond, 60*time.Millisecond) {
		t.Error("expected timeout when the plan is never written")
	}
}

func TestWaitForStablePlanEmptyPath(t *testing.T) {
	pl := plan.New("") // Path() == ""
	if waitForStablePlan(pl, time.Millisecond, time.Millisecond, 10*time.Millisecond) {
		t.Error("empty worktree should not settle")
	}
}

// Guard the file layout the poll depends on: plan.New(wt).Path() is
// <wt>/.claude/plan.md.
func TestPlanPathLayout(t *testing.T) {
	wt := t.TempDir()
	want := filepath.Join(wt, ".claude", "plan.md")
	if got := plan.New(wt).Path(); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
	// sanity: a real write lands there
	if err := plan.New(wt).Write("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("expected plan at %q: %v", want, err)
	}
}
