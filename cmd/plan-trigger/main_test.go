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

// fakeHerdr installs a stub `herdr` on HERDR_BIN_PATH that answers `agent list`
// with a single sibling agent, logs every invocation's argv, and — simulating
// the coding agent — writes writePlan to planPath when the prompt is submitted
// (`pane send-keys ... Enter`). This deterministically orders the plan write
// AFTER run() captures its pre-injection baseline, exactly as the real agent
// would. writePlan may be empty to simulate an agent that never drafts.
func fakeHerdr(t *testing.T, planPath, writePlan string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "herdr")
	log := filepath.Join(dir, "calls.log")
	writeStanza := ""
	if writePlan != "" {
		writeStanza = `if [ "$1" = "pane" ] && [ "$2" = "send-keys" ]; then
  mkdir -p "$(dirname "` + planPath + `")"
  printf '%s' ` + shellQuote(writePlan) + ` > "` + planPath + `"
fi`
	}
	script := `#!/usr/bin/env bash
echo "$@" >> "` + log + `"
if [ "$1" = "agent" ] && [ "$2" = "list" ]; then
  echo '{"result":{"agents":[{"agent":"claude","agent_status":"working","pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1"}]}}'
fi
` + writeStanza + `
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

// shellQuote single-quotes s for safe embedding in the fake herdr script.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func TestRunEndToEnd(t *testing.T) {
	wt := t.TempDir()
	pl := plan.New(wt)
	log := fakeHerdr(t, pl.Path(), "# Goal\n\nplanned\n")

	var out bytes.Buffer
	if err := runWith([]string{wt, "add a widget"}, &out, 5*time.Millisecond, 20*time.Millisecond, 5*time.Second); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out.String(), pl.Path()) {
		t.Errorf("stdout = %q, want it to name the plan path", out.String())
	}
	if got, _ := pl.Read(); !strings.Contains(got, "planned") {
		t.Errorf("plan not written: %q", got)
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

func TestRunEndToEndTimesOutOnStalePlanWithoutRedraft(t *testing.T) {
	// A stale plan.md exists from a prior run and the agent never redrafts (fake
	// writes nothing on submit). run() must NOT falsely succeed on the stale file
	// — it times out, so the shell glue reports failure instead of opening the
	// editor on the old plan.
	wt := t.TempDir()
	pl := plan.New(wt)
	if err := pl.Write("# Goal\n\nSTALE from a prior run\n"); err != nil {
		t.Fatal(err)
	}
	fakeHerdr(t, pl.Path(), "") // no redraft on submit

	var out bytes.Buffer
	err := runWith([]string{wt}, &out, 5*time.Millisecond, 20*time.Millisecond, 120*time.Millisecond)
	if err == nil {
		t.Fatal("run should time out when no fresh plan is written over a stale one")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error = %v, want a timeout", err)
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
	ok := waitForStablePlan(pl, fileState{}, 5*time.Millisecond, 30*time.Millisecond, 2*time.Second)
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

	ok := waitForStablePlan(pl, fileState{}, 5*time.Millisecond, 40*time.Millisecond, 3*time.Second)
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
	if waitForStablePlan(pl, fileState{}, 5*time.Millisecond, 20*time.Millisecond, 60*time.Millisecond) {
		t.Error("expected timeout when the plan is never written")
	}
}

func TestWaitForStablePlanEmptyPath(t *testing.T) {
	pl := plan.New("") // Path() == ""
	if waitForStablePlan(pl, fileState{}, time.Millisecond, time.Millisecond, 10*time.Millisecond) {
		t.Error("empty worktree should not settle")
	}
}

func TestWaitForStablePlanIgnoresStalePreexisting(t *testing.T) {
	// A plan.md from a prior (rejected) run persists on disk. With that file as
	// the baseline and no new write, the wait must time out — never settle on the
	// stale plan. This is the regression the code review caught.
	wt := t.TempDir()
	pl := plan.New(wt)
	if err := pl.Write("# Goal\n\nstale from a prior run\n"); err != nil {
		t.Fatal(err)
	}
	baseline := statFile(pl.Path())
	if !baseline.exists {
		t.Fatal("precondition: baseline plan should exist")
	}
	if waitForStablePlan(pl, baseline, 5*time.Millisecond, 20*time.Millisecond, 80*time.Millisecond) {
		t.Error("stale pre-existing plan (unchanged from baseline) must not settle")
	}
}

func TestWaitForStablePlanSettlesOnFreshWriteOverStale(t *testing.T) {
	// Same stale baseline, but this time the agent overwrites it with a new plan.
	// The wait must settle only after the fresh write, not on the stale content.
	wt := t.TempDir()
	pl := plan.New(wt)
	if err := pl.Write("# Goal\n\nold\n"); err != nil {
		t.Fatal(err)
	}
	baseline := statFile(pl.Path())

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(20 * time.Millisecond)
		if err := pl.Write("# Goal\n\na genuinely new and longer plan body\n"); err != nil {
			t.Errorf("write: %v", err)
		}
	}()

	ok := waitForStablePlan(pl, baseline, 5*time.Millisecond, 30*time.Millisecond, 2*time.Second)
	wg.Wait()
	if !ok {
		t.Fatal("a fresh write over a stale plan should settle")
	}
	// The settled content must be the fresh one, not the stale baseline.
	got, _ := pl.Read()
	if !strings.Contains(got, "genuinely new") {
		t.Errorf("settled on stale content: %q", got)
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
