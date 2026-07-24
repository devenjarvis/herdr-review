// Command herdr-planeditor is the plugin's pane program: a full-screen Bubble
// Tea editor that a human uses to review, fold, edit, and approve a plan a
// coding agent drafted into .claude/plan.md.
//
// It runs with its cwd set to the worktree under review (herdr opens the pane
// with --cwd <worktree>), so the plan file is <cwd>/.claude/plan.md. On approve
// the editor exits with an approved outcome; wiring that to a build-agent
// handoff is Task 5.
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/devenjarvis/herdr-planeditor/internal/editor"
	"github.com/devenjarvis/herdr-planeditor/internal/plan"
)

func main() {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "herdr-planeditor: %v\n", err)
		os.Exit(1)
	}

	pl := plan.New(wd)
	m := editor.New(pl, 80, 24)

	final, err := tea.NewProgram(m).Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "herdr-planeditor: %v\n", err)
		os.Exit(1)
	}

	// The caller (and, in Task 5, the herdr handoff) acts on the outcome. For now
	// report it so the flow is observable end-to-end.
	if fm, ok := final.(editor.Model); ok && fm.Outcome() == editor.OutcomeApproved {
		fmt.Fprintln(os.Stderr, "herdr-planeditor: plan approved")
	}
}
