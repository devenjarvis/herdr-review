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
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/devenjarvis/herdr-planeditor/internal/editor"
	"github.com/devenjarvis/herdr-planeditor/internal/herdr"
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
	worktree := resolveWorktree(args, os.Getenv("HERDR_PLUGIN_CONTEXT_JSON"))
	pl := plan.New(worktree)

	final, err := tea.NewProgram(editor.New(pl, 80, 24)).Run()
	if err != nil {
		return fmt.Errorf("running editor: %w", err)
	}

	fm, ok := final.(editor.Model)
	if !ok || fm.Outcome() != editor.OutcomeApproved {
		// Rejected, closed, or an internal error: exit without launching a build.
		return nil
	}

	// Approved: open a fresh build-agent pane at the worktree. Any herdr error
	// (including no place to open the pane) is surfaced as a line, not a panic.
	pane, err := herdr.OpenBuildPane(worktree, prompts.BuildAgentArgv())
	if err != nil {
		return fmt.Errorf("launch build agent: %w", err)
	}
	fmt.Fprintf(stderr, "herdr-planeditor: build agent launched in pane %s\n", pane)
	return nil
}

// resolveWorktree resolves the worktree root, in priority order: an explicit
// arg the shell glue passes, the focused-pane/workspace cwd from the plugin
// context JSON, then the process cwd (the editor pane's cwd is the worktree).
func resolveWorktree(args []string, contextJSON string) string {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return args[0]
	}
	if cwd := worktreeFromContext(contextJSON); cwd != "" {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// worktreeFromContext extracts a worktree path from HERDR_PLUGIN_CONTEXT_JSON,
// preferring the focused pane's cwd and falling back to the workspace cwd.
func worktreeFromContext(contextJSON string) string {
	if strings.TrimSpace(contextJSON) == "" {
		return ""
	}
	var ctx struct {
		FocusedPaneCwd string `json:"focused_pane_cwd"`
		WorkspaceCwd   string `json:"workspace_cwd"`
	}
	if err := json.Unmarshal([]byte(contextJSON), &ctx); err != nil {
		return ""
	}
	if ctx.FocusedPaneCwd != "" {
		return ctx.FocusedPaneCwd
	}
	return ctx.WorkspaceCwd
}
