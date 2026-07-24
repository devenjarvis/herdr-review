// Package editor is the full-screen Bubble Tea plan editor: it renders a
// worktree's .claude/plan.md and lets a human scroll, fold, edit, save, and
// approve or reject it. It is the plugin's editor pane program's core model.
//
// It is lifted from refrain's internal/tui/planeditor_* editor and decoupled
// from refrain's *agent.Session: the editor now operates over an internal/plan
// Plan (a worktree path) instead of a live session, and the revise/question/
// drafting modes — which existed only to talk to refrain's drafter subprocess
// and ask_user socket — are dropped. Only scroll-mode and edit-mode remain.
package editor

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/devenjarvis/herdr-planeditor/internal/mdrender"
	"github.com/devenjarvis/herdr-planeditor/internal/plan"
)

// Outcome is the editor's terminal result, read by the caller after the program
// exits to decide whether to launch the build agent.
type Outcome int

const (
	// OutcomePending means the editor exited without an explicit decision
	// (e.g. an internal error). Treated as a reject by callers.
	OutcomePending Outcome = iota
	// OutcomeApproved means the human approved the plan; the caller should hand
	// off to a build agent.
	OutcomeApproved
	// OutcomeRejected means the human rejected/closed the editor; nothing is sent.
	OutcomeRejected
)

// planSection represents one H1 or H2 ATX section in the plan. headingLine is
// the 0-based source-line index of the `#`/`##` line; nextLine is the index of
// the next sibling-or-ancestor heading (or end-of-lines). level is 1 or 2.
// heading is the trimmed text after the `#` characters.
type planSection struct {
	headingLine int
	nextLine    int
	level       int
	heading     string
}

// parsePlanSections walks LineContexts and builds the ordered section list.
// preamble lines before the first H1/H2 are not represented here; callers
// handle them as source lines [0, sections[0].headingLine).
func parsePlanSections(srcLines []string, ctxs []mdrender.LineCtx) []planSection {
	var sections []planSection
	for i, ctx := range ctxs {
		if ctx.Kind == mdrender.LineHeading && ctx.HeadingLevel <= 2 {
			heading := strings.TrimSpace(strings.TrimLeft(srcLines[i], "#\t "))
			sections = append(sections, planSection{
				headingLine: i,
				level:       ctx.HeadingLevel,
				heading:     heading,
			})
		}
	}
	// Fill nextLine: each section ends where the next one begins (or at len(srcLines)).
	for i := range sections {
		if i+1 < len(sections) {
			sections[i].nextLine = sections[i+1].headingLine
		} else {
			sections[i].nextLine = len(srcLines)
		}
	}
	return sections
}

// defaultSectionFolded returns the initial fold state for a section.
// H1 sections and H2 Spec/Tasks/Goal are expanded; every other H2 is collapsed.
func defaultSectionFolded(heading string, level int) bool {
	if level == 1 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(heading)) {
	case "spec", "tasks", "goal":
		return false
	}
	return true
}

// planEditorMode is the editor's current input mode. The default is scroll-mode
// (read-only navigation); `i` enters edit-mode.
type planEditorMode int

const (
	planEditorModeScroll planEditorMode = iota
	planEditorModeEdit
)

// Model renders a worktree's .claude/plan.md and lets the user scroll, fold, or
// edit it directly via a textarea, then approve or reject. It is the top-level
// Bubble Tea model for the editor pane program.
type Model struct {
	pl   *plan.Plan // the plan file this editor operates over
	name string     // display name in the header (worktree basename)

	doc docEditor // shared textarea, renderer, dimensions, scrollOff

	mode            planEditorMode
	planText        string // last-loaded plan content; used in scroll mode
	dirty           bool   // textarea has unsaved edits relative to file
	saveNote        string // transient confirmation ("saved") or error
	saveAt          time.Time
	saveNoteVisible bool // saveNote still within its 3s display window; refreshed on tick
	errMsg          string

	// sections is the ordered list of H1/H2 sections parsed from the current
	// plan. folds maps section heading name to its current fold state (true =
	// collapsed). Both are repopulated by reload() and preserved across edits
	// for headings that survive.
	sections      []planSection
	folds         map[string]bool
	sectionCursor int // index into sections of the cursor-selected section

	// displayCache memoises the post-wrap, post-style display lines for the
	// current textarea value at the current width. Invalidated by content hash
	// so edits always re-derive. foldsHash is part of the key because a fold
	// toggle changes the displayed lines without changing the plan content.
	// sectionDisplayStart[i] is the display-line index where sections[i]'s
	// heading appears.
	displayCache        []string
	displayCacheKey     displayCacheKey
	sectionDisplayStart []int

	outcome Outcome
}

// displayCacheKey gates the editor-local cache of display lines. width matters
// because re-wrap depends on it; valueHash matters because edits change the
// content; foldsHash captures the current fold state so toggling a fold
// invalidates the cache even when the plan content is unchanged.
type displayCacheKey struct {
	width         int
	valueHash     [32]byte
	foldsHash     [32]byte
	sectionCursor int
}

// New constructs a fresh editor model bound to pl. Plan content is loaded from
// disk on construction.
func New(pl *plan.Plan, width, height int) Model {
	name := ""
	if pl != nil && pl.Worktree != "" {
		name = filepath.Base(pl.Worktree)
	}
	m := Model{
		pl:   pl,
		name: name,
		mode: planEditorModeScroll,
	}
	m.doc = newDocEditor(width, height)
	m.reload()
	return m
}

// Outcome returns the editor's terminal decision, read by the caller after the
// program exits.
func (m Model) Outcome() Outcome { return m.outcome }

// SetSize updates internal width/height and resizes the textarea. We clamp
// scroll here because shrinking the height also shrinks bodyHeight, which can
// leave scrollOff above its new max.
func (m *Model) SetSize(w, h int) {
	m.doc.SetSize(w, h)
	m.clampScroll()
}

// SetError sets a one-shot error message rendered below the header until the
// next interaction.
func (m *Model) SetError(s string) { m.errMsg = s }

// refreshDerived recomputes the save-note visibility window from the editor's
// timestamps. Driven by the tick so View()/renderHeader stay pure: they read
// the stored field instead of calling time.Since at render time.
func (m *Model) refreshDerived(now time.Time) {
	m.saveNoteVisible = m.saveNote != "" && now.Sub(m.saveAt) < 3*time.Second
}

// reload rereads the plan file from disk and resets dirty/scroll state. It
// repopulates sections and seeds folds with default values.
func (m *Model) reload() {
	if m.pl == nil {
		return
	}
	planText, err := m.pl.Read()
	if err != nil {
		m.errMsg = "read plan: " + err.Error()
		return
	}
	m.planText = planText
	m.doc.SetValue(planText)
	m.dirty = false
	m.doc.scrollOff = 0
	m.rebuildSections()
}

// rebuildSections parses the current plan into sections and applies the default
// fold policy to every heading. It does NOT preserve existing fold state;
// callers that need preservation must do so explicitly.
//
// Fold state is keyed by heading text, not position. If two H2s share a name
// (non-canonical but user-editable) they collapse/expand together — accepted
// rather than introducing a positional disambiguator.
func (m *Model) rebuildSections() {
	v := m.doc.Value()
	srcLines := splitPlanLines(v)
	ctxs := m.doc.renderer.LineContexts(v)
	newSections := parsePlanSections(srcLines, ctxs)
	newFolds := make(map[string]bool, len(newSections))
	for _, s := range newSections {
		newFolds[s.heading] = defaultSectionFolded(s.heading, s.level)
	}
	m.sections = newSections
	m.folds = newFolds
	m.clampCursor()
}

// rebuildSectionsPreservingFolds rebuilds section boundaries from the current
// textarea value, restoring fold state for any heading that survives the edit.
// New headings receive the default fold policy; vanished headings are dropped.
func (m *Model) rebuildSectionsPreservingFolds() {
	savedFolds := make(map[string]bool, len(m.folds))
	for heading, folded := range m.folds {
		savedFolds[heading] = folded
	}
	m.rebuildSections()
	for _, s := range m.sections {
		if saved, ok := savedFolds[s.heading]; ok {
			m.folds[s.heading] = saved
		}
	}
}

// splitPlanLines splits plan content on "\n", matching mdrender's convention.
func splitPlanLines(planText string) []string {
	if planText == "" {
		return nil
	}
	return strings.Split(planText, "\n")
}

// foldsHashFor computes a stable hash over the current fold state so it can be
// included in displayCacheKey.
func (m *Model) foldsHashFor() [32]byte {
	var sb strings.Builder
	for _, s := range m.sections {
		folded := m.folds[s.heading]
		if folded {
			fmt.Fprintf(&sb, "%s|1\n", s.heading)
		} else {
			fmt.Fprintf(&sb, "%s|0\n", s.heading)
		}
	}
	return sha256.Sum256([]byte(sb.String()))
}

// invalidateDisplayCache zeroes the display cache key so the next displayLines
// call rebuilds from scratch.
func (m *Model) invalidateDisplayCache() {
	m.displayCacheKey = displayCacheKey{}
	m.displayCache = nil
	m.sectionDisplayStart = nil
}

func (m *Model) clampScroll() {
	m.doc.ClampScroll(len(m.displayLines()))
}

// scrollToCursor adjusts scrollOff so the heading of sectionCursor's section is
// visible within the body viewport.
func (m *Model) scrollToCursor() {
	if len(m.sectionDisplayStart) == 0 {
		m.displayLines()
	}
	if m.sectionCursor < 0 || m.sectionCursor >= len(m.sectionDisplayStart) {
		return
	}
	headingLine := m.sectionDisplayStart[m.sectionCursor]
	body := m.doc.BodyHeight(5)
	if headingLine < m.doc.scrollOff {
		m.doc.scrollOff = headingLine
	} else if headingLine >= m.doc.scrollOff+body {
		m.doc.scrollOff = headingLine - body + 1
	}
	m.clampScroll()
}

func (m *Model) clampCursor() {
	if len(m.sections) == 0 {
		m.sectionCursor = 0
		return
	}
	last := len(m.sections) - 1
	if m.sectionCursor > last {
		m.sectionCursor = last
	}
	if m.sectionCursor < 0 {
		m.sectionCursor = 0
	}
}
