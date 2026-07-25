package editor

import (
	"crypto/sha256"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/devenjarvis/herdr-planeditor/internal/mdrender"
)

// displayLines returns the fold-aware, post-wrap, post-style ANSI display lines
// for the current textarea content at the current width. Collapsed sections
// appear as a single line with ▶ glyph, heading text, and hidden-line count.
// Expanded sections prepend ▼ to the heading line. Preamble lines (before the
// first H1/H2) are always shown.
//
// Result is cached on (width, valueHash, foldsHash, sectionCursor); the renderer
// itself caches at a coarser grain so cross-frame reuse is cheap.
//
// sectionDisplayStart is populated as a side-effect of building the cache so
// navigation ([ and ]) and tab-fold detection can look up section positions
// without re-scanning.
func (m *Model) displayLines() []string {
	v := m.doc.Value()
	if v == "" {
		return nil
	}
	w := m.doc.ContentWidth()
	key := displayCacheKey{
		width:         w,
		valueHash:     sha256.Sum256([]byte(v)),
		foldsHash:     m.foldsHashFor(),
		sectionCursor: m.sectionCursor,
	}
	if m.displayCache != nil && m.displayCacheKey == key {
		return m.displayCache
	}

	// If there are no sections at all, fall back to the plain renderer path.
	if len(m.sections) == 0 {
		out := m.doc.renderer.RenderLines(v, w)
		m.displayCache = out
		m.displayCacheKey = key
		m.sectionDisplayStart = nil
		return out
	}

	srcLines := splitPlanLines(v)
	ctxs := m.doc.renderer.LineContexts(v)
	sectionStarts := make([]int, len(m.sections))

	out := make([]string, 0, len(srcLines))

	// Preamble: source lines before the first section heading.
	preambleEnd := m.sections[0].headingLine
	for i := 0; i < preambleEnd && i < len(srcLines); i++ {
		var ctx mdrender.LineCtx
		if i < len(ctxs) {
			ctx = ctxs[i]
		}
		out = append(out, m.doc.StyledScrollLines(srcLines[i], ctx, w)...)
	}

	// Sections.
	for si, s := range m.sections {
		sectionStarts[si] = len(out)
		folded := m.folds[s.heading]

		// Render the heading line with ▼/▶ glyph.
		var headingCtx mdrender.LineCtx
		if s.headingLine < len(ctxs) {
			headingCtx = ctxs[s.headingLine]
		}
		headingSegs := m.doc.renderer.StyleLine(srcLines[s.headingLine], headingCtx, w)
		if len(headingSegs) == 0 {
			headingSegs = []string{""}
		}
		glyphStyle := StyleSubtle
		if si == m.sectionCursor {
			glyphStyle = StyleActive
		}
		glyph := glyphStyle.Render("▼ ")
		if folded {
			glyph = glyphStyle.Render("▶ ")
		}
		headingLine := glyph + headingSegs[0]
		if folded {
			// Count hidden source lines. Only strip a trailing "" for the last
			// section (where strings.Split produces a spurious empty entry from
			// the final \n). For mid-plan sections the final "" is a real blank
			// line the user typed before the next heading and should be counted.
			hiddenSlice := srcLines[s.headingLine+1 : s.nextLine]
			hiddenCount := len(hiddenSlice)
			if s.nextLine == len(srcLines) && hiddenCount > 0 && hiddenSlice[hiddenCount-1] == "" {
				hiddenCount--
			}
			headingLine += StyleSubtle.Render(fmt.Sprintf("  · %d lines", hiddenCount))
		}
		out = append(out, headingLine)
		// Additional wrapped heading segments (rare but possible on narrow terminals).
		out = append(out, headingSegs[1:]...)

		// Inject underline decoration for H1/H2 headings when expanded, matching
		// what RenderLines produces so scroll-mode line counts stay in sync.
		if !folded && headingCtx.HeadingLevel >= 1 && headingCtx.HeadingLevel <= 2 {
			headingTextWidth := ansi.StringWidth(srcLines[s.headingLine])
			out = append(out, m.doc.renderer.HeadingUnderline(headingCtx.HeadingLevel, headingTextWidth, w))
		}

		if folded {
			continue
		}

		// Expanded: emit all content lines within this section.
		for i := s.headingLine + 1; i < s.nextLine && i < len(srcLines); i++ {
			var ctx mdrender.LineCtx
			if i < len(ctxs) {
				ctx = ctxs[i]
			}
			out = append(out, m.doc.StyledScrollLines(srcLines[i], ctx, w)...)
		}
	}

	// Apply centering: prepend left-margin padding after all fold glyphs so the
	// glyph stays at the content edge, not pushed into the margin.
	if leftPad := m.doc.DisplayLeftPad(); leftPad > 0 {
		pad := strings.Repeat(" ", leftPad)
		for i, line := range out {
			out[i] = pad + line
		}
	}

	m.displayCache = out
	m.displayCacheKey = key
	m.sectionDisplayStart = sectionStarts
	return out
}

// View renders the full-page plan editor as an alt-screen view.
func (m Model) View() tea.View {
	var lines []string
	lines = append(lines, m.renderHeader())
	lines = append(lines, StyleSubtle.Render(strings.Repeat("─", max(1, innerWidth(m.doc.width)))))

	statusLine := m.renderStatusLine()
	statusLines := 0
	if statusLine != "" {
		lines = append(lines, statusLine)
		statusLines = 1
	}

	const footerLineCount = 2 // divider + hints
	bodyH := m.doc.height - 2 - statusLines - footerLineCount
	if bodyH < 1 {
		bodyH = 1
	}

	var body string
	switch m.mode {
	case planEditorModeEdit:
		body = m.doc.CenteredBlock(m.doc.textarea.View())
	default:
		body = m.renderBody()
	}
	body = fillHeight(body, m.doc.width, bodyH)
	lines = append(lines, body)

	lines = append(lines, m.renderFooter())

	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

func (m *Model) renderHeader() string {
	title := StyleTitle.Render("PLAN")
	left := title
	if m.name != "" {
		left = title + "  " + StyleSubtle.Render("›") + "  " + m.name
	}
	rightLabel := ""
	switch {
	case m.dirty:
		rightLabel = StyleWarning.Render("● unsaved")
	case m.saveNoteVisible:
		rightLabel = StyleSuccess.Render(m.saveNote)
	}
	gap := m.doc.width - ansi.StringWidth(left) - ansi.StringWidth(rightLabel) - 4
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + rightLabel
}

func (m *Model) renderStatusLine() string {
	if m.errMsg != "" {
		return StyleError.Render(m.errMsg)
	}
	return ""
}

func (m *Model) renderBody() string {
	all := m.displayLines()
	if len(all) == 0 {
		return StyleSubtle.Render("(no plan content yet — press i to start writing)")
	}
	// Use a local start (in ScrollWindow) so View() stays pure — never mutate
	// m.doc.scrollOff from the render path. Update()/SetSize keep it in range.
	return m.doc.ScrollWindow(all, m.doc.BodyHeight(5))
}

func (m *Model) renderFooter() string {
	var hints string
	switch m.mode {
	case planEditorModeEdit:
		hints = StyleActive.Render("ctrl+s") + StyleSubtle.Render(" save  ") +
			StyleActive.Render("esc") + StyleSubtle.Render(" cancel edit")
	default:
		hints = StyleActive.Render("j/k") + StyleSubtle.Render(" navigate  ") +
			StyleActive.Render("tab") + StyleSubtle.Render(" fold  ") +
			StyleActive.Render("Z") + StyleSubtle.Render(" toggle all  ") +
			StyleActive.Render("i") + StyleSubtle.Render(" edit  ") +
			StyleActive.Render("a") + StyleSubtle.Render(" approve → build  ") +
			StyleActive.Render("q") + StyleSubtle.Render(" reject")
	}
	divider := StyleSubtle.Render(strings.Repeat("─", max(1, innerWidth(m.doc.width))))
	return divider + "\n" + hints
}
