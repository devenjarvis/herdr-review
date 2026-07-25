// Package paneenv resolves the herdr pane environment the plugin binaries run
// under — chiefly the worktree root, which both the editor and the plan-trigger
// need. herdr opens a plugin pane with its cwd set to the worktree, and injects
// a HERDR_PLUGIN_CONTEXT_JSON describing the focused pane / workspace.
package paneenv

import (
	"encoding/json"
	"os"
	"strings"
)

// PaneWorktree resolves the worktree for a plugin PANE program (the editor): an
// explicit arg the shell glue passes, else the pane's own process cwd — which
// herdr sets to the --cwd the pane was opened with, i.e. the worktree. It never
// returns "".
//
// Unlike ResolveWorktree it deliberately does NOT consult
// HERDR_PLUGIN_CONTEXT_JSON: that context describes the pane that was FOCUSED
// when the editor pane was opened (the coding agent's pane), whose cwd is not
// necessarily the repo the editor should show. The editor pane's own cwd is
// authoritative.
func PaneWorktree(args []string) string {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return args[0]
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// ResolveWorktree resolves the worktree root for an ACTION command, in priority
// order: an explicit arg the shell glue passes, the focused-pane/workspace cwd
// from the plugin context JSON (an action runs against the focused agent pane,
// so its cwd is the worktree), then the process cwd. It never returns "".
func ResolveWorktree(args []string, contextJSON string) string {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return args[0]
	}
	if cwd := WorktreeFromContext(contextJSON); cwd != "" {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// WorktreeFromContext extracts a worktree path from HERDR_PLUGIN_CONTEXT_JSON,
// preferring the focused pane's cwd and falling back to the workspace cwd.
// Returns "" when the JSON is empty, unparseable, or carries neither field.
func WorktreeFromContext(contextJSON string) string {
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
