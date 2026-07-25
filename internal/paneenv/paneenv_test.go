package paneenv

import (
	"os"
	"testing"
)

func TestPaneWorktreePrefersArgThenCwd(t *testing.T) {
	if got := PaneWorktree([]string{"/repo/wt"}); got != "/repo/wt" {
		t.Errorf("explicit arg: got %q, want /repo/wt", got)
	}
	// No arg: the pane's own cwd, never HERDR_PLUGIN_CONTEXT_JSON. Set a context
	// pointing elsewhere to prove it is ignored.
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{"focused_pane_cwd":"/somewhere/else"}`)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got := PaneWorktree(nil); got != wd {
		t.Errorf("no arg: got %q, want cwd %q (context JSON must be ignored)", got, wd)
	}
	if got := PaneWorktree([]string{"  "}); got != wd {
		t.Errorf("blank arg: got %q, want cwd %q", got, wd)
	}
}

func TestResolveWorktree(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		contextJSON string
		want        string
	}{
		{
			name: "explicit arg wins",
			args: []string{"/repo/wt"},
			// context is ignored when an arg is present
			contextJSON: `{"focused_pane_cwd":"/other"}`,
			want:        "/repo/wt",
		},
		{
			name:        "blank arg falls through to context",
			args:        []string{"  "},
			contextJSON: `{"focused_pane_cwd":"/from/ctx"}`,
			want:        "/from/ctx",
		},
		{
			name:        "focused pane cwd preferred over workspace cwd",
			args:        nil,
			contextJSON: `{"focused_pane_cwd":"/focused","workspace_cwd":"/ws"}`,
			want:        "/focused",
		},
		{
			name:        "workspace cwd used when focused pane cwd absent",
			args:        nil,
			contextJSON: `{"workspace_cwd":"/ws"}`,
			want:        "/ws",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveWorktree(tt.args, tt.contextJSON); got != tt.want {
				t.Errorf("ResolveWorktree(%v, %q) = %q, want %q", tt.args, tt.contextJSON, got, tt.want)
			}
		})
	}
}

func TestResolveWorktreeFallsBackToCwd(t *testing.T) {
	// No arg, no context, and (with an unparseable context) empty extraction:
	// resolveWorktree must return a non-empty path (the process cwd), never "".
	if got := ResolveWorktree(nil, "not json"); got == "" {
		t.Error("resolveWorktree should fall back to a non-empty cwd")
	}
}

func TestWorktreeFromContext(t *testing.T) {
	if got := WorktreeFromContext(""); got != "" {
		t.Errorf("empty context = %q, want \"\"", got)
	}
	if got := WorktreeFromContext("{bad json"); got != "" {
		t.Errorf("bad json = %q, want \"\"", got)
	}
	if got := WorktreeFromContext(`{"focused_pane_cwd":"/x"}`); got != "/x" {
		t.Errorf("got %q, want /x", got)
	}
}
