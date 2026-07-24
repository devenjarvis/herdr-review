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

// ResolveWorktree resolves the worktree root, in priority order: an explicit arg
// the shell glue passes, the focused-pane/workspace cwd from the plugin context
// JSON, then the process cwd (a plugin pane's cwd is the worktree). It never
// returns "".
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
