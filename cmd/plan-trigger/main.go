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

// run performs the inject-and-wait orchestration. args is [worktree [task...]];
// an empty worktree falls back to the plugin context / cwd, and an empty task
// lets the agent plan the work already discussed in the session.
func run(args []string, stdout io.Writer) error {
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

	// Inject the instruction (literal, no Enter), then submit with a separate
	// key press — the stable send-text/send-keys split herdr documents.
	if err := herdr.SendText(pane, prompts.PlanningInstruction(task)); err != nil {
		return fmt.Errorf("send planning instruction: %w", err)
	}
	if err := herdr.SendKeys(pane, "Enter"); err != nil {
		return fmt.Errorf("submit planning instruction: %w", err)
	}

	pl := plan.New(worktree)
	if !waitForStablePlan(pl, pollInterval, settleWindow, maxWait) {
		return fmt.Errorf("timed out after %s waiting for %s", maxWait, pl.Path())
	}
	fmt.Fprintf(stdout, "plan drafted at %s\n", pl.Path())
	return nil
}

// waitForStablePlan blocks until pl's file exists and its mtime+size have been
// unchanged for settleFor, or maxWait elapses. Returns true if the plan settled,
// false on timeout. Polling on mtime+size lets an agent still writing reset the
// settle clock so we never open a half-written plan.
func waitForStablePlan(pl *plan.Plan, poll, settleFor, max time.Duration) bool {
	path := pl.Path()
	if path == "" {
		return false
	}
	deadline := time.Now().Add(max)
	var lastMod time.Time
	var lastSize int64
	var stableSince time.Time
	for {
		fi, err := os.Stat(path)
		switch {
		case err != nil:
			// Not written yet; keep the settle clock unstarted.
			stableSince = time.Time{}
		case fi.ModTime() != lastMod || fi.Size() != lastSize:
			// Changed since the last poll: (re)start the settle clock.
			lastMod, lastSize = fi.ModTime(), fi.Size()
			stableSince = time.Now()
		default:
			// Unchanged: done once it has held still long enough.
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
