package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/devenjarvis/herdr-planeditor/internal/plan"
)

const samplePlan = `# Goal

Ship the thing.

## Spec

1. It works.

## Context

- foo.go:10 does the thing

## Reuse

- none

## Risks

- unknown

## Tasks

- [ ] First task
  - Files: a.go
- [x] Second task

## Verification

- go test ./...

## Not in scope

- Windows
`

// newTestEditor writes samplePlan into a temp worktree and returns an editor
// over it plus the Plan handle.
func newTestEditor(t *testing.T) (Model, *plan.Plan) {
	t.Helper()
	wt := t.TempDir()
	pl := plan.New(wt)
	if err := pl.Write(samplePlan); err != nil {
		t.Fatalf("seed plan: %v", err)
	}
	return New(pl, 80, 24), pl
}

func runeKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }
func ctrlKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
func codeKey(c rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: c} }

// send routes msg through Update and returns the next Model.
func send(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	nm, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want editor.Model", next)
	}
	return nm, cmd
}

// isQuit reports whether cmd resolves to tea.QuitMsg.
func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestNewLoadsPlanAndDefaultFolds(t *testing.T) {
	m, _ := newTestEditor(t)
	if m.planText != samplePlan {
		t.Fatalf("plan not loaded")
	}
	// Sections: Goal(H1), Spec, Context, Reuse, Risks, Tasks, Verification, Not in scope.
	wantHeadings := []string{"Goal", "Spec", "Context", "Reuse", "Risks", "Tasks", "Verification", "Not in scope"}
	if len(m.sections) != len(wantHeadings) {
		t.Fatalf("got %d sections, want %d", len(m.sections), len(wantHeadings))
	}
	for i, h := range wantHeadings {
		if m.sections[i].heading != h {
			t.Errorf("section %d = %q, want %q", i, m.sections[i].heading, h)
		}
	}
	// Default fold policy: H1 (Goal) + Spec/Tasks/Goal expanded; other H2s collapsed.
	expanded := map[string]bool{"Goal": true, "Spec": true, "Tasks": true}
	for _, s := range m.sections {
		folded := m.folds[s.heading]
		wantExpanded := expanded[s.heading]
		if folded == wantExpanded {
			t.Errorf("section %q folded=%v, want expanded=%v", s.heading, folded, wantExpanded)
		}
	}
}

func TestScrollNavMovesCursor(t *testing.T) {
	m, _ := newTestEditor(t)
	if m.sectionCursor != 0 {
		t.Fatalf("initial cursor = %d, want 0", m.sectionCursor)
	}
	m, _ = send(t, m, runeKey('j'))
	if m.sectionCursor != 1 {
		t.Errorf("after j cursor = %d, want 1", m.sectionCursor)
	}
	m, _ = send(t, m, runeKey('k'))
	if m.sectionCursor != 0 {
		t.Errorf("after k cursor = %d, want 0", m.sectionCursor)
	}
	// k at top clamps.
	m, _ = send(t, m, runeKey('k'))
	if m.sectionCursor != 0 {
		t.Errorf("k at top = %d, want 0 (clamped)", m.sectionCursor)
	}
}

func TestTabTogglesFold(t *testing.T) {
	m, _ := newTestEditor(t)
	// Cursor on Goal (index 0), which is expanded by default.
	if m.folds["Goal"] {
		t.Fatal("Goal should start expanded")
	}
	m, _ = send(t, m, codeKey(tea.KeyTab))
	if !m.folds["Goal"] {
		t.Error("after tab, Goal should be folded")
	}
	m, _ = send(t, m, codeKey(tea.KeyTab))
	if m.folds["Goal"] {
		t.Error("after second tab, Goal should be expanded")
	}
}

func TestZCollapsesAllThenExpandsAll(t *testing.T) {
	m, _ := newTestEditor(t)
	// Some sections start expanded; Z collapses all.
	m, _ = send(t, m, runeKey('Z'))
	for _, s := range m.sections {
		if !m.folds[s.heading] {
			t.Errorf("after Z, %q should be folded", s.heading)
		}
	}
	// All folded now; Z expands all.
	m, _ = send(t, m, runeKey('Z'))
	for _, s := range m.sections {
		if m.folds[s.heading] {
			t.Errorf("after second Z, %q should be expanded", s.heading)
		}
	}
}

func TestEditModeSaveWritesToDisk(t *testing.T) {
	m, pl := newTestEditor(t)
	// Enter edit mode.
	m, _ = send(t, m, runeKey('i'))
	if m.mode != planEditorModeEdit {
		t.Fatalf("i did not enter edit mode")
	}
	// Type a character; the textarea should register content and mark dirty.
	m, _ = send(t, m, runeKey('X'))
	if !m.dirty {
		t.Fatal("typing should set dirty")
	}
	// Save.
	m, _ = send(t, m, ctrlKey('s'))
	if m.dirty {
		t.Error("ctrl+s should clear dirty")
	}
	if m.saveNote != "saved" {
		t.Errorf("saveNote = %q, want \"saved\"", m.saveNote)
	}
	onDisk, err := pl.Read()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(onDisk, "X") {
		t.Errorf("disk content missing typed char: %q", onDisk)
	}
	if onDisk != m.doc.Value() {
		t.Errorf("disk content != textarea value")
	}
}

func TestEditModeEscReturnsToScrollPreservingEdits(t *testing.T) {
	m, _ := newTestEditor(t)
	m, _ = send(t, m, runeKey('i'))
	m, _ = send(t, m, runeKey('X'))
	m, _ = send(t, m, codeKey(tea.KeyEscape))
	if m.mode != planEditorModeScroll {
		t.Errorf("esc should return to scroll mode")
	}
	if !m.dirty {
		t.Errorf("esc should preserve unsaved edits (dirty stays true)")
	}
}

func TestApproveWritesDirtyBufferAndQuits(t *testing.T) {
	m, pl := newTestEditor(t)
	// Make a dirty edit, back out to scroll without saving.
	m, _ = send(t, m, runeKey('i'))
	m, _ = send(t, m, runeKey('X'))
	m, _ = send(t, m, codeKey(tea.KeyEscape))
	if !m.dirty {
		t.Fatal("precondition: expected dirty buffer")
	}
	// Approve.
	m, cmd := send(t, m, runeKey('a'))
	if m.Outcome() != OutcomeApproved {
		t.Errorf("outcome = %v, want Approved", m.Outcome())
	}
	if !isQuit(cmd) {
		t.Error("approve should return tea.Quit")
	}
	// The dirty buffer was flushed to disk before approving.
	onDisk, _ := pl.Read()
	if !strings.Contains(onDisk, "X") {
		t.Errorf("approve did not flush dirty buffer to disk: %q", onDisk)
	}
}

func TestApproveOnEmptyPlanRefuses(t *testing.T) {
	wt := t.TempDir()
	pl := plan.New(wt)
	if err := pl.Write("   \n"); err != nil {
		t.Fatal(err)
	}
	m := New(pl, 80, 24)
	m, cmd := send(t, m, runeKey('a'))
	if m.Outcome() != OutcomePending {
		t.Errorf("empty-plan approve should not set an outcome, got %v", m.Outcome())
	}
	if isQuit(cmd) {
		t.Error("empty-plan approve should not quit")
	}
	if m.errMsg == "" {
		t.Error("empty-plan approve should surface an inline error")
	}
}

func TestRejectQuits(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{runeKey('q'), codeKey(tea.KeyEscape)} {
		m, _ := newTestEditor(t)
		m, cmd := send(t, m, k)
		if m.Outcome() != OutcomeRejected {
			t.Errorf("%q: outcome = %v, want Rejected", k.String(), m.Outcome())
		}
		if !isQuit(cmd) {
			t.Errorf("%q: reject should return tea.Quit", k.String())
		}
	}
}

func TestFoldToggleInvalidatesDisplayCache(t *testing.T) {
	m, _ := newTestEditor(t)
	before := strings.Join(m.displayLines(), "\n")
	m, _ = send(t, m, codeKey(tea.KeyTab)) // fold Goal
	after := strings.Join(m.displayLines(), "\n")
	if before == after {
		t.Error("folding a section should change the rendered display lines")
	}
}

func TestReloadReflectsExternalPlan(t *testing.T) {
	m, pl := newTestEditor(t)
	// Overwrite the plan file on disk, then reload.
	newContent := "# Goal\n\nDifferent goal.\n"
	if err := os.WriteFile(filepath.Join(pl.Worktree, ".claude", "plan.md"), []byte(newContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reload()
	if m.planText != newContent {
		t.Errorf("reload did not pick up external content")
	}
	if len(m.sections) != 1 || m.sections[0].heading != "Goal" {
		t.Errorf("reload did not rebuild sections: %+v", m.sections)
	}
}
