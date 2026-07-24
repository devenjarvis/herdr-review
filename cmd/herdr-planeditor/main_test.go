package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/herdr-planeditor/internal/editor"
	"github.com/devenjarvis/herdr-planeditor/internal/prompts"
)

// fakeHerdr installs a stub `herdr` on HERDR_BIN_PATH that answers `pane split`
// with a new pane id and logs every invocation's argv. Returns the log path.
// exitCode lets a test force the build-pane open to fail.
func fakeHerdr(t *testing.T, exitCode int) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "herdr")
	log := filepath.Join(dir, "calls.log")
	script := `#!/usr/bin/env bash
echo "$@" >> "` + log + `"
if [ ` + strconv.Itoa(exitCode) + ` -ne 0 ]; then exit ` + strconv.Itoa(exitCode) + `; fi
if [ "$1" = "pane" ] && [ "$2" = "split" ]; then
  echo '{"result":{"pane":{"pane_id":"w1:build"}}}'
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", bin)
	return log
}

func TestHandoffApprovedLaunchesBuildAgent(t *testing.T) {
	log := fakeHerdr(t, 0)
	var stderr bytes.Buffer
	if err := handoff(editor.OutcomeApproved, "/repo/wt", &stderr); err != nil {
		t.Fatalf("handoff: %v", err)
	}
	calls, _ := os.ReadFile(log)
	got := string(calls)
	// It must split a pane at the worktree and run claude with the build prompts.
	if !strings.Contains(got, "pane split --cwd /repo/wt --focus") {
		t.Errorf("missing pane split with cwd; calls:\n%s", got)
	}
	if !strings.Contains(got, "pane run w1:build claude --append-system-prompt") {
		t.Errorf("missing build-agent launch; calls:\n%s", got)
	}
	if !strings.Contains(got, prompts.BuildFromPlanPrompt) {
		t.Errorf("build-from-plan prompt not passed; calls:\n%s", got)
	}
	if !strings.Contains(stderr.String(), "w1:build") {
		t.Errorf("stderr should report the launched pane, got %q", stderr.String())
	}
}

func TestHandoffRejectedIsNoop(t *testing.T) {
	log := fakeHerdr(t, 0)
	for _, o := range []editor.Outcome{editor.OutcomeRejected, editor.OutcomePending} {
		var stderr bytes.Buffer
		if err := handoff(o, "/repo/wt", &stderr); err != nil {
			t.Errorf("handoff(%v) = %v, want nil", o, err)
		}
	}
	if calls, _ := os.ReadFile(log); len(calls) != 0 {
		t.Errorf("rejected/pending handoff must not call herdr; got:\n%s", calls)
	}
}

func TestHandoffSurfacesHerdrError(t *testing.T) {
	fakeHerdr(t, 3) // every herdr call fails
	var stderr bytes.Buffer
	err := handoff(editor.OutcomeApproved, "/repo/wt", &stderr)
	if err == nil {
		t.Fatal("expected an error when the build pane fails to open")
	}
	if !strings.Contains(err.Error(), "launch build agent") {
		t.Errorf("error = %v, want it wrapped as \"launch build agent\"", err)
	}
}
