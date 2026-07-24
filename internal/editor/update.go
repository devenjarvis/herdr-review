package editor

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// tickMsg drives the save-note visibility window so the "saved" confirmation
// expires without requiring a keypress.
type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Init loads the initial tick. Plan content is already loaded in New; the first
// tea.WindowSizeMsg sizes the viewport.
func (m Model) Init() tea.Cmd { return tickCmd() }

// Update routes messages: window resize, the save-note tick, and key events by
// mode. Approve and reject set the outcome and quit; the caller reads Outcome()
// from the final model after Run returns.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.SetSize(msg.Width, msg.Height)
		return m, nil
	case tickMsg:
		m.refreshDerived(time.Time(msg))
		return m, tickCmd()
	case tea.KeyPressMsg:
		m.errMsg = ""
		var cmd tea.Cmd
		switch m.mode {
		case planEditorModeEdit:
			cmd = m.updateEdit(msg)
		default:
			cmd = m.updateScroll(msg)
		}
		return m, cmd
	default:
		// Forward other events (cursor blink, paste, etc.) to the textarea while
		// editing so it stays responsive.
		if m.mode == planEditorModeEdit {
			var cmd tea.Cmd
			m.doc, cmd = m.doc.Update(msg)
			return m, cmd
		}
		return m, nil
	}
}

// quit records the outcome and returns tea.Quit.
func (m *Model) quit(o Outcome) tea.Cmd {
	m.outcome = o
	return tea.Quit
}

func (m *Model) updateScroll(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		// Reject: close the editor without handing off. esc and q are equivalent
		// here — there is no separate session to abandon.
		return m.quit(OutcomeRejected)
	case "j", "down":
		if len(m.sections) > 0 {
			m.sectionCursor++
			m.clampCursor()
			m.scrollToCursor()
		}
		return nil
	case "k", "up":
		if len(m.sections) > 0 {
			m.sectionCursor--
			m.clampCursor()
			m.scrollToCursor()
		}
		return nil
	case "ctrl+d", "pgdown":
		m.doc.scrollOff += m.doc.BodyHeight(5) / 2
		m.clampScroll()
		return nil
	case "ctrl+u", "pgup":
		m.doc.scrollOff -= m.doc.BodyHeight(5) / 2
		if m.doc.scrollOff < 0 {
			m.doc.scrollOff = 0
		}
		return nil
	case "g", "home":
		m.doc.scrollOff = 0
		return nil
	case "G", "end":
		m.doc.scrollOff = len(m.displayLines())
		m.clampScroll()
		return nil
	case "tab":
		idx := m.sectionCursor
		if idx >= 0 && idx < len(m.sections) {
			heading := m.sections[idx].heading
			m.folds[heading] = !m.folds[heading]
			m.invalidateDisplayCache()
			m.scrollToCursor()
		}
		return nil
	case "]":
		if len(m.sections) > 0 {
			m.sectionCursor++
			m.clampCursor()
			m.scrollToCursor()
		}
		return nil
	case "[":
		if len(m.sections) > 0 {
			m.sectionCursor--
			m.clampCursor()
			m.scrollToCursor()
		}
		return nil
	case "Z":
		// If any section is expanded, collapse all; otherwise expand all.
		anyExpanded := false
		for _, s := range m.sections {
			if !m.folds[s.heading] {
				anyExpanded = true
				break
			}
		}
		for _, s := range m.sections {
			m.folds[s.heading] = anyExpanded
		}
		m.invalidateDisplayCache()
		m.clampScroll()
		return nil
	case "i":
		m.mode = planEditorModeEdit
		return m.doc.Focus()
	case "a":
		if m.pl == nil {
			return nil
		}
		// Persist any pending textarea edits before approving so the spawned
		// agent reads exactly what the user saw. Approve is a no-op on an empty
		// plan; the editor surfaces an inline error and stays put.
		val := m.doc.Value()
		if strings.TrimSpace(val) == "" {
			m.errMsg = "Plan is empty — edit first."
			return nil
		}
		if m.dirty {
			if err := m.pl.Write(val); err != nil {
				m.errMsg = "save plan: " + err.Error()
				return nil
			}
			m.planText = val
			m.dirty = false
		}
		return m.quit(OutcomeApproved)
	}
	return nil
}

func (m *Model) updateEdit(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		// Preserve any in-progress edits — esc only blurs the textarea so the
		// user can scroll and approve without losing typed content. The dirty
		// indicator stays visible until ctrl+s or `a` writes to disk.
		m.doc.Blur()
		m.rebuildSectionsPreservingFolds()
		m.mode = planEditorModeScroll
		return nil
	case "ctrl+s":
		if m.pl == nil {
			return nil
		}
		val := m.doc.Value()
		if err := m.pl.Write(val); err != nil {
			m.errMsg = "save plan: " + err.Error()
			return nil
		}
		m.planText = val
		m.dirty = false
		m.saveNote = "saved"
		m.saveAt = time.Now()
		m.saveNoteVisible = true
		m.rebuildSectionsPreservingFolds()
		return nil
	}
	prev := m.doc.Value()
	var cmd tea.Cmd
	m.doc, cmd = m.doc.Update(msg)
	if m.doc.Value() != prev {
		m.dirty = true
	}
	return cmd
}
