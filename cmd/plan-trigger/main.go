// Command plan-trigger is the orchestration half of the `plan` action: it
// resolves the sibling coding-agent pane, injects the embedded planning
// instruction, submits it, and blocks until the agent has written a stable
// .claude/plan.md. The shell glue then opens the editor pane on that file.
//
// Completion is detected by polling the plan file until it exists and its
// mtime+size have been unchanged for a short settle window. This is herdr's
// sanctioned fallback signal and is preferred here over `agent wait --until
// idle`: an already-idle agent would satisfy the wait before it starts
// drafting, and an unbounded wait risks hanging. The file itself is the
// authoritative "the plan is ready" signal.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/devenjarvis/herdr-planeditor/internal/herdr"
	"github.com/devenjarvis/herdr-planeditor/internal/paneenv"
	"github.com/devenjarvis/herdr-planeditor/internal/plan"
	"github.com/devenjarvis/herdr-planeditor/internal/prompts"
)

const (
	// pollInterval is how often the plan file is stat'd while waiting.
	pollInterval = 1 * time.Second
	// settleWindow is how long the plan file must be unchanged to count as done.
	settleWindow = 2 * time.Second
	// maxWait bounds the whole wait so a stuck agent doesn't block forever.
	maxWait = 5 * time.Minute
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "plan-trigger: %v\n", err)
		os.Exit(1)
	}
}

// run performs the inject-and-wait orchestration with the production timing
// constants. args is [worktree [task...]]; an empty worktree falls back to the
// plugin context / cwd, and an empty task lets the agent plan the work already
// discussed in the session.
func run(args []string, stdout io.Writer) error {
	return runWith(args, stdout, pollInterval, settleWindow, maxWait)
}

// runWith is run parameterized on the poll/settle/max durations so tests can
// drive it fast.
func runWith(args []string, stdout io.Writer, poll, settle, max time.Duration) error {
	worktreeArg := ""
	task := ""
	if len(args) > 0 {
		worktreeArg = args[0]
	}
	if len(args) > 1 {
		task = strings.Join(args[1:], " ")
	}
	worktree := paneenv.ResolveWorktree([]string{worktreeArg}, os.Getenv("HERDR_PLUGIN_CONTEXT_JSON"))

	pane, err := herdr.ResolveAgentPane()
	if err != nil {
		return fmt.Errorf("resolve agent pane: %w", err)
	}

	pl := plan.New(worktree)
	// Snapshot the plan file BEFORE injecting: a rejected/incomplete plan.md
	// from a prior run persists on disk (it is gitignored), so presence alone is
	// not a "the agent just wrote this" signal. waitForStablePlan requires a
	// change relative to this baseline before it can settle.
	baseline := statFile(pl.Path())

	// Inject the instruction (literal, no Enter), then submit with a separate
	// key press — the stable send-text/send-keys split herdr documents.
	if err := herdr.SendText(pane, prompts.PlanningInstruction(task)); err != nil {
		return fmt.Errorf("send planning instruction: %w", err)
	}
	if err := herdr.SendKeys(pane, "Enter"); err != nil {
		return fmt.Errorf("submit planning instruction: %w", err)
	}

	if !waitForStablePlan(pl, baseline, poll, settle, max) {
		return fmt.Errorf("timed out after %s waiting for a fresh %s", max, pl.Path())
	}
	fmt.Fprintf(stdout, "plan drafted at %s\n", pl.Path())
	return nil
}

// fileState is a plan file's identity for change detection: whether it exists
// and, if so, its mtime and size.
type fileState struct {
	exists bool
	mod    time.Time
	size   int64
}

// statFile returns the current fileState of path (exists=false on any stat error).
func statFile(path string) fileState {
	if path == "" {
		return fileState{}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fileState{}
	}
	return fileState{exists: true, mod: fi.ModTime(), size: fi.Size()}
}

// differsFrom reports whether s is a different file than base: newly present, or
// present with a changed mtime or size. An atomic plan write (temp+rename) always
// bumps mtime, so a genuine re-draft is detected even if the byte length matches.
func (s fileState) differsFrom(base fileState) bool {
	if !s.exists {
		return false
	}
	return !base.exists || !s.mod.Equal(base.mod) || s.size != base.size
}

// waitForStablePlan blocks until pl's file has (a) changed relative to baseline
// and (b) then held its mtime+size unchanged for settleFor, or until max
// elapses. Returns true only when a fresh plan has settled, false on timeout.
// Requiring a change from baseline means a stale pre-existing plan.md never
// counts as done; the settle window means a half-written plan never does either.
func waitForStablePlan(pl *plan.Plan, baseline fileState, poll, settleFor, max time.Duration) bool {
	path := pl.Path()
	if path == "" {
		return false
	}
	deadline := time.Now().Add(max)
	changed := false
	var last fileState
	var stableSince time.Time
	for {
		cur := statFile(path)
		switch {
		case !changed:
			// Wait for the first difference from the pre-injection baseline.
			if cur.differsFrom(baseline) {
				changed = true
				last = cur
				stableSince = time.Now()
			}
		case cur.mod != last.mod || cur.size != last.size || !cur.exists:
			// Still being written (or momentarily vanished): restart the clock.
			last = cur
			stableSince = time.Now()
		default:
			if !stableSince.IsZero() && time.Since(stableSince) >= settleFor {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(poll)
	}
}
