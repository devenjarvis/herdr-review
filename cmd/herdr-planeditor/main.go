// Command herdr-planeditor is the plugin's pane program: a full-screen Bubble
// Tea editor that a human uses to review, fold, edit, and approve a plan that a
// coding agent drafted into .claude/plan.md.
//
// This file is the Task 1 scaffold stub: it proves a herdr popup pane can host
// an alt-screen Bubble Tea program, reads the HERDR_* environment herdr injects,
// and exits cleanly on q. The real editor (Task 4) and the approve/reject
// handoff (Task 5) replace the stub model below.
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func main() {
	p := tea.NewProgram(newStubModel())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "herdr-planeditor: %v\n", err)
		os.Exit(1)
	}
}

// herdrEnvVars are the environment variables herdr injects into a pane program.
// Listing them lets the stub prove the pane delivers them.
var herdrEnvVars = []string{
	"HERDR_BIN_PATH",
	"HERDR_SOCKET_PATH",
	"HERDR_PLUGIN_ROOT",
	"HERDR_PLUGIN_CONFIG_DIR",
	"HERDR_PLUGIN_STATE_DIR",
	"HERDR_WORKSPACE_ID",
	"HERDR_TAB_ID",
	"HERDR_PANE_ID",
	"HERDR_PLUGIN_CONTEXT_JSON",
}

type stubModel struct {
	env    map[string]string
	width  int
	height int
}

func newStubModel() stubModel {
	env := make(map[string]string, len(herdrEnvVars))
	for _, k := range herdrEnvVars {
		env[k] = os.Getenv(k)
	}
	return stubModel{env: env}
}

func (m stubModel) Init() tea.Cmd { return nil }

func (m stubModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch {
		case msg.Code == 'q', msg.Code == tea.KeyEscape,
			msg.Code == 'c' && msg.Mod == tea.ModCtrl:
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m stubModel) View() tea.View {
	var b strings.Builder
	b.WriteString("herdr-planeditor (Task 1 stub)\n")
	b.WriteString(fmt.Sprintf("pane size: %dx%d\n\n", m.width, m.height))
	b.WriteString("HERDR environment:\n")
	keys := make([]string, 0, len(m.env))
	for k := range m.env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := m.env[k]
		if v == "" {
			v = "(unset)"
		}
		b.WriteString(fmt.Sprintf("  %-26s %s\n", k, v))
	}
	b.WriteString("\npress q to quit")
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}
