// Command herdr-planeditor is the plugin's pane program: a full-screen Bubble
// Tea editor a human uses to review, fold, edit, and approve a plan a coding
// agent drafted into .claude/plan.md.
//
// It runs with its cwd set to the worktree under review (herdr opens the pane
// with --cwd <worktree>), so the plan file is <worktree>/.claude/plan.md. On
// approve it opens a fresh build-agent pane wired to execute the plan; on reject
// it exits without sending anything.
package main

import (
	"fmt"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/devenjarvis/herdr-planeditor/internal/editor"
	"github.com/devenjarvis/herdr-planeditor/internal/herdr"
	"github.com/devenjarvis/herdr-planeditor/internal/paneenv"
	"github.com/devenjarvis/herdr-planeditor/internal/plan"
	"github.com/devenjarvis/herdr-planeditor/internal/prompts"
)

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "herdr-planeditor: %v\n", err)
		os.Exit(1)
	}
}

// run drives the editor over the resolved worktree's plan and, on approval,
// launches the build agent. Kept separate from main so the wiring is testable.
func run(args []string, stderr io.Writer) error {
	// The editor is a PANE program: its worktree is its own cwd (herdr sets it to
	// the --cwd the pane was opened with), NOT the context JSON's focused-pane cwd.
	worktree := paneenv.PaneWorktree(args)
	pl := plan.New(worktree)

	final, err := tea.NewProgram(editor.New(pl, 80, 24)).Run()
	if err != nil {
		return fmt.Errorf("running editor: %w", err)
	}

	outcome := editor.OutcomePending
	if fm, ok := final.(editor.Model); ok {
		outcome = fm.Outcome()
	}
	return handoff(outcome, worktree, stderr)
}

// handoff launches the build agent when the plan was approved, and is a no-op on
// any other outcome (rejected, closed, or an internal error): the editor exits
// without sending anything. Any herdr error is returned so the caller surfaces
// it as a line, never a panic. Kept separate from run so it is testable without
// launching the interactive editor.
func handoff(outcome editor.Outcome, worktree string, stderr io.Writer) error {
	if outcome != editor.OutcomeApproved {
		return nil
	}
	pane, err := herdr.OpenBuildPane(worktree, prompts.BuildAgentArgv())
	if err != nil {
		return fmt.Errorf("launch build agent: %w", err)
	}
	fmt.Fprintf(stderr, "herdr-planeditor: build agent launched in pane %s\n", pane)
	return nil
}
