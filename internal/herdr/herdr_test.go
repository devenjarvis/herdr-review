package herdr

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// agent returns one agent entry shaped like real `herdr agent list` output.
func agent(pane, tab, ws string) AgentPane {
	return AgentPane{
		Agent:       "claude",
		AgentStatus: "working",
		PaneID:      pane,
		TabID:       tab,
		WorkspaceID: ws,
	}
}

// nonAgentPane returns one non-agent pane as herdr lists it live: agent_status
// "unknown", no "agent" field — a plugin sidebar or a plain shell.
func nonAgentPane(pane, tab, ws string) AgentPane {
	return AgentPane{
		Agent:       "",
		AgentStatus: "unknown",
		PaneID:      pane,
		TabID:       tab,
		WorkspaceID: ws,
	}
}

func TestPickAgent(t *testing.T) {
	tests := []struct {
		name     string
		agents   []AgentPane
		tab      string
		ws       string
		me       string
		wantPane string
		wantErr  error
	}{
		{
			name:     "prefers the tab agent over the workspace",
			agents:   []AgentPane{agent("w8:p1", "w8:t1", "w8"), agent("w8:p2", "w8:t2", "w8")},
			tab:      "w8:t2",
			ws:       "w8",
			wantPane: "w8:p2",
		},
		{
			name:     "falls back to the sole workspace agent",
			agents:   []AgentPane{agent("w8:p1", "w8:t1", "w8")},
			tab:      "w8:tX",
			ws:       "w8",
			wantPane: "w8:p1",
		},
		{
			name:     "excludes self so the real agent resolves",
			agents:   []AgentPane{agent("w8:p1", "w8:t1", "w8"), agent("w8:p5", "w8:t1", "w8")},
			tab:      "w8:t1",
			ws:       "w8",
			me:       "w8:p5",
			wantPane: "w8:p1",
		},
		{
			name:     "non-agent panes do not make the tab ambiguous",
			agents:   []AgentPane{agent("w3:p1", "w3:t1", "w3"), nonAgentPane("w3:p4", "w3:t1", "w3")},
			tab:      "w3:t1",
			ws:       "w3",
			me:       "w3:p5",
			wantPane: "w3:p1",
		},
		{
			name:    "only non-agent panes refuse as no-agent",
			agents:  []AgentPane{nonAgentPane("w3:p2", "w3:t1", "w3"), nonAgentPane("w3:p4", "w3:t1", "w3")},
			tab:     "w3:t1",
			wantErr: ErrNoAgent,
		},
		{
			name:    "no matching agent refuses as no-agent",
			agents:  []AgentPane{agent("w9:p1", "w9:t1", "w9")},
			tab:     "w8:t1",
			ws:      "w8",
			wantErr: ErrNoAgent,
		},
		{
			name:    "two workspace agents refuse as several",
			agents:  []AgentPane{agent("w8:p1", "w8:t1", "w8"), agent("w8:p2", "w8:t2", "w8")},
			tab:     "w8:tZ",
			ws:      "w8",
			wantErr: ErrSeveral,
		},
		{
			name:    "two tab agents refuse as several even without a workspace id",
			agents:  []AgentPane{agent("w8:p1", "w8:t1", "w8"), agent("w8:p2", "w8:t1", "w8")},
			tab:     "w8:t1",
			wantErr: ErrSeveral,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pane, err := pickAgent(tt.agents, tt.tab, tt.ws, tt.me)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("pickAgent error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("pickAgent unexpected error: %v", err)
			}
			if pane != tt.wantPane {
				t.Fatalf("pickAgent pane = %q, want %q", pane, tt.wantPane)
			}
		})
	}
}

func TestParseAgents(t *testing.T) {
	wrapped := `{"result":{"agents":[{"agent":"claude","agent_status":"working","pane_id":"w8:p1","tab_id":"w8:t1","workspace_id":"w8"}]}}`
	got, err := parseAgents(wrapped)
	if err != nil {
		t.Fatalf("parseAgents(wrapped) unexpected error: %v", err)
	}
	want := []AgentPane{agent("w8:p1", "w8:t1", "w8")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseAgents(wrapped) = %+v, want %+v", got, want)
	}

	if _, err := parseAgents("[]"); err == nil {
		t.Fatal("parseAgents(\"[]\") = nil error, want error")
	}
}

func TestParseAgentsNonAgentPane(t *testing.T) {
	// A pane with a null "agent" field projects to an empty Agent (not an agent).
	wrapped := `{"result":{"agents":[{"agent":null,"agent_status":"unknown","pane_id":"w3:p4","tab_id":"w3:t1","workspace_id":"w3"}]}}`
	got, err := parseAgents(wrapped)
	if err != nil {
		t.Fatalf("parseAgents unexpected error: %v", err)
	}
	want := []AgentPane{nonAgentPane("w3:p4", "w3:t1", "w3")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseAgents = %+v, want %+v", got, want)
	}
	if got[0].isAgent() {
		t.Fatal("non-agent pane reported isAgent() = true")
	}
}

// writeFakeHerdr writes an executable fake herdr script to a temp dir, points
// HERDR_BIN_PATH at it, and returns the path to the argv log. body is extra
// shell appended after the argv is logged, e.g. to echo JSON on stdout.
func writeFakeHerdr(t *testing.T, body string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "argv.log")
	binPath := filepath.Join(dir, "herdr")
	// Each invocation appends its args (one per line) then a "---" separator, so
	// the test can recover exact argv including args that contain spaces.
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" >> '" + logPath + "'\n" +
		"echo '---' >> '" + logPath + "'\n" +
		body
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", binPath)
	return logPath
}

// readRecords reads the argv log into one []string of args per invocation.
func readRecords(t *testing.T, logPath string) [][]string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reading argv log: %v", err)
	}
	var records [][]string
	var cur []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "---" {
			records = append(records, cur)
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	return records
}

func assertRecords(t *testing.T, logPath string, want [][]string) {
	t.Helper()
	got := readRecords(t, logPath)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv records = %v, want %v", got, want)
	}
}

func TestResolveAgentPane(t *testing.T) {
	listJSON := `{"result":{"agents":[` +
		`{"agent":"claude","agent_status":"working","pane_id":"w8:p1","tab_id":"w8:t1","workspace_id":"w8"},` +
		`{"agent":"claude","agent_status":"idle","pane_id":"w8:p5","tab_id":"w8:t1","workspace_id":"w8"}` +
		`]}}`
	body := "case \"$1 $2\" in\n" +
		"'agent list') echo '" + listJSON + "' ;;\n" +
		"esac\n"
	logPath := writeFakeHerdr(t, body)
	t.Setenv("HERDR_TAB_ID", "w8:t1")
	t.Setenv("HERDR_WORKSPACE_ID", "w8")
	t.Setenv("HERDR_PANE_ID", "w8:p5")

	pane, err := ResolveAgentPane()
	if err != nil {
		t.Fatalf("ResolveAgentPane unexpected error: %v", err)
	}
	if pane != "w8:p1" {
		t.Fatalf("ResolveAgentPane = %q, want %q", pane, "w8:p1")
	}
	assertRecords(t, logPath, [][]string{{"agent", "list"}})
}

func TestSendText(t *testing.T) {
	logPath := writeFakeHerdr(t, "")
	if err := SendText("w8:p1", "hello world"); err != nil {
		t.Fatalf("SendText error: %v", err)
	}
	assertRecords(t, logPath, [][]string{{"pane", "send-text", "w8:p1", "hello world"}})
}

func TestSendKeys(t *testing.T) {
	logPath := writeFakeHerdr(t, "")
	if err := SendKeys("w8:p1", "Enter"); err != nil {
		t.Fatalf("SendKeys error: %v", err)
	}
	assertRecords(t, logPath, [][]string{{"pane", "send-keys", "w8:p1", "Enter"}})
}

func TestFocus(t *testing.T) {
	logPath := writeFakeHerdr(t, "")
	if err := Focus("w8:p1"); err != nil {
		t.Fatalf("Focus error: %v", err)
	}
	assertRecords(t, logPath, [][]string{{"agent", "focus", "w8:p1"}})
}

func TestWaitUntil(t *testing.T) {
	logPath := writeFakeHerdr(t, "")
	if err := WaitUntil("w8:p1", "done"); err != nil {
		t.Fatalf("WaitUntil error: %v", err)
	}
	assertRecords(t, logPath, [][]string{{"agent", "wait", "w8:p1", "--until", "done"}})
}

func TestOpenBuildPane(t *testing.T) {
	splitJSON := `{"result":{"pane":{"pane_id":"w8:p9"}}}`
	body := "case \"$1 $2\" in\n" +
		"'pane split') echo '" + splitJSON + "' ;;\n" +
		"esac\n"
	logPath := writeFakeHerdr(t, body)

	pane, err := OpenBuildPane("/repo/dir", []string{"go", "build", "./..."})
	if err != nil {
		t.Fatalf("OpenBuildPane error: %v", err)
	}
	if pane != "w8:p9" {
		t.Fatalf("OpenBuildPane = %q, want %q", pane, "w8:p9")
	}
	assertRecords(t, logPath, [][]string{
		{"pane", "split", "--cwd", "/repo/dir", "--focus"},
		{"pane", "run", "w8:p9", "go", "build", "./..."},
	})
}

func TestOpenBuildPaneFallbackPaneID(t *testing.T) {
	// When `.result.pane` is absent, fall back to `.result.pane_id`.
	splitJSON := `{"result":{"pane_id":"w8:p7"}}`
	body := "case \"$1 $2\" in\n" +
		"'pane split') echo '" + splitJSON + "' ;;\n" +
		"esac\n"
	logPath := writeFakeHerdr(t, body)

	pane, err := OpenBuildPane("/repo/dir", []string{"make"})
	if err != nil {
		t.Fatalf("OpenBuildPane error: %v", err)
	}
	if pane != "w8:p7" {
		t.Fatalf("OpenBuildPane = %q, want %q", pane, "w8:p7")
	}
	assertRecords(t, logPath, [][]string{
		{"pane", "split", "--cwd", "/repo/dir", "--focus"},
		{"pane", "run", "w8:p7", "make"},
	})
}
