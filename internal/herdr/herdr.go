// Package herdr is a thin, well-tested wrapper over the `herdr` CLI.
//
// It is pure process/JSON glue: it resolves the agent pane to send to, sends
// text and keys to panes, focuses and waits on agents, and opens build panes.
// It contains no TUI code and no plan logic. Every call shells out to the herdr
// binary named by $HERDR_BIN_PATH (defaulting to "herdr").
//
// The agent-pane resolution logic is ported faithfully from the shipping Rust
// plugin herdr-reviewr (see specs/herdr-host.md and docs/herdr-api-notes.md):
// the send target is the sole agent in this tab, else the sole agent in this
// workspace, always excluding our own pane.
package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// AgentPane is one entry from `herdr agent list`, projected to plain strings.
type AgentPane struct {
	// Agent is the "agent" field; empty when the pane is not an agent (a plugin
	// sidebar or a plain shell), which herdr lists with a null/absent "agent".
	Agent       string
	AgentStatus string
	PaneID      string
	TabID       string
	WorkspaceID string
}

// isAgent reports whether this pane counts as an agent: only entries carrying a
// non-empty "agent" field do. `herdr agent list` returns every pane, and a
// non-agent pane has agent_status "unknown" and no "agent" field.
func (a AgentPane) isAgent() bool { return a.Agent != "" }

// ErrNoAgent means no agent pane could be resolved to send to.
var ErrNoAgent = errors.New("no agent here")

// ErrSeveral means several agent panes matched, so the target is ambiguous.
var ErrSeveral = errors.New("several agents here")

// binPath returns the herdr binary to run: $HERDR_BIN_PATH, or "herdr".
func binPath() string {
	if p := os.Getenv("HERDR_BIN_PATH"); p != "" {
		return p
	}
	return "herdr"
}

// run executes `herdr <args...>` and returns its stdout. On a non-zero exit it
// returns an error including the trimmed stderr and the args that were run.
func run(args ...string) (string, error) {
	out, err := exec.Command(binPath(), args...).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr := strings.TrimSpace(string(exitErr.Stderr))
			return "", fmt.Errorf("herdr %v failed: %s", args, stderr)
		}
		return "", fmt.Errorf("running herdr %v: %w", args, err)
	}
	return string(out), nil
}

// agentListResponse is the envelope returned by `herdr agent list`.
type agentListResponse struct {
	Result struct {
		Agents []agentPaneRaw `json:"agents"`
	} `json:"result"`
}

// agentPaneRaw mirrors the wire shape, where "agent" may be null/absent.
type agentPaneRaw struct {
	Agent       *string `json:"agent"`
	AgentStatus string  `json:"agent_status"`
	PaneID      string  `json:"pane_id"`
	TabID       string  `json:"tab_id"`
	WorkspaceID string  `json:"workspace_id"`
}

// parseAgents parses the documented `result.agents` envelope from `herdr agent
// list`. A bare array (or any other shape) is an error.
func parseAgents(data string) ([]AgentPane, error) {
	var resp agentListResponse
	if err := json.Unmarshal([]byte(data), &resp); err != nil {
		return nil, fmt.Errorf("parsing agent list: %w", err)
	}
	agents := make([]AgentPane, len(resp.Result.Agents))
	for i, a := range resp.Result.Agents {
		agent := ""
		if a.Agent != nil {
			agent = *a.Agent
		}
		agents[i] = AgentPane{
			Agent:       agent,
			AgentStatus: a.AgentStatus,
			PaneID:      a.PaneID,
			TabID:       a.TabID,
			WorkspaceID: a.WorkspaceID,
		}
	}
	return agents, nil
}

// candidates returns the real agents whose projected id equals want, ignoring
// our own pane me. Only entries carrying an "agent" field count. An empty want
// (unset) yields no candidates; an empty me (unset) excludes nothing.
func candidates(agents []AgentPane, want, me string, id func(AgentPane) string) []AgentPane {
	if want == "" {
		return nil
	}
	var out []AgentPane
	for _, a := range agents {
		if !a.isAgent() {
			continue
		}
		if id(a) != want {
			continue
		}
		if me != "" && a.PaneID == me {
			continue
		}
		out = append(out, a)
	}
	return out
}

// pickAgent picks the agent pane to send to: the sole agent in this tab, else
// the sole agent in this workspace, always excluding our own pane me. Empty
// string arguments mean unset.
//
// The workspace candidates are a superset of the tab candidates whenever both
// ids are present, so the refusal reason reads off the widest scope: no
// candidates anywhere is ErrNoAgent, anything else is ErrSeveral.
func pickAgent(agents []AgentPane, tab, ws, me string) (string, error) {
	inTab := candidates(agents, tab, me, func(a AgentPane) string { return a.TabID })
	if len(inTab) == 1 {
		return inTab[0].PaneID, nil
	}
	inWS := candidates(agents, ws, me, func(a AgentPane) string { return a.WorkspaceID })
	switch {
	case len(inWS) == 1:
		return inWS[0].PaneID, nil
	case len(inWS) == 0 && len(inTab) == 0:
		return "", ErrNoAgent
	default:
		return "", ErrSeveral
	}
}

// ResolveAgentPane resolves the agent pane to send to, using the HERDR_TAB_ID,
// HERDR_WORKSPACE_ID, and HERDR_PANE_ID env vars and the live `herdr agent
// list`. It returns the pane id, or a descriptive error distinguishing "no
// agent" from "several agents".
func ResolveAgentPane() (string, error) {
	tab := os.Getenv("HERDR_TAB_ID")
	ws := os.Getenv("HERDR_WORKSPACE_ID")
	me := os.Getenv("HERDR_PANE_ID")
	out, err := run("agent", "list")
	if err != nil {
		return "", err
	}
	agents, err := parseAgents(out)
	if err != nil {
		return "", err
	}
	pane, err := pickAgent(agents, tab, ws, me)
	if err != nil {
		switch {
		case errors.Is(err, ErrNoAgent):
			return "", fmt.Errorf("no agent here to send to: %w", err)
		case errors.Is(err, ErrSeveral):
			return "", fmt.Errorf("several agents here, cannot pick one: %w", err)
		default:
			return "", err
		}
	}
	return pane, nil
}

// SendText writes literal text into the pane's input, without submitting it.
func SendText(pane, text string) error {
	_, err := run("pane", "send-text", pane, text)
	return err
}

// SendKeys sends logical keys to the pane, used to submit (e.g. keys="Enter").
func SendKeys(pane, keys string) error {
	_, err := run("pane", "send-keys", pane, keys)
	return err
}

// Focus focuses the agent pane so the human can add context and submit.
func Focus(pane string) error {
	_, err := run("agent", "focus", pane)
	return err
}

// WaitUntil blocks until the agent in pane reaches state (one of done, idle,
// working, blocked).
func WaitUntil(pane, state string) error {
	_, err := run("agent", "wait", pane, "--until", state)
	return err
}

// paneSplitResult is the JSON shape of a `herdr pane split` result. The exact
// shape is validated against live herdr in Task 5; here we accept either
// `.result.pane.pane_id` or `.result.pane_id`.
type paneSplitResult struct {
	Result struct {
		Pane *struct {
			PaneID string `json:"pane_id"`
		} `json:"pane"`
		PaneID string `json:"pane_id"`
	} `json:"result"`
}

// parsePaneID extracts the new pane id from a `herdr pane split` result, trying
// `.result.pane.pane_id` first and falling back to `.result.pane_id`.
func parsePaneID(data string) (string, error) {
	var resp paneSplitResult
	if err := json.Unmarshal([]byte(data), &resp); err != nil {
		return "", fmt.Errorf("parsing pane split result: %w", err)
	}
	if resp.Result.Pane != nil && resp.Result.Pane.PaneID != "" {
		return resp.Result.Pane.PaneID, nil
	}
	if resp.Result.PaneID != "" {
		return resp.Result.PaneID, nil
	}
	return "", fmt.Errorf("no pane_id in pane split result: %s", strings.TrimSpace(data))
}

// OpenBuildPane opens a new pane at cwd running the command argv, and returns
// its pane id. It splits a focused pane, parses the new pane id from the result
// (see parsePaneID for the accepted JSON shapes — validated against live herdr
// in Task 5), then runs argv in that pane. The argv contract is what tests pin.
func OpenBuildPane(cwd string, argv []string) (string, error) {
	out, err := run("pane", "split", "--cwd", cwd, "--focus")
	if err != nil {
		return "", err
	}
	paneID, err := parsePaneID(out)
	if err != nil {
		return "", err
	}
	runArgs := append([]string{"pane", "run", paneID}, argv...)
	if _, err := run(runArgs...); err != nil {
		return "", err
	}
	return paneID, nil
}
