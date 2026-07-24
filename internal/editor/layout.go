package editor

import "github.com/charmbracelet/lipgloss"

// Layout primitives, lifted from refrain's internal/tui/layout.go (reduced to
// what the editor needs). All helpers are pure (inputs -> ints/string) and read
// no model or global state.

const (
	// borderWidth is the column/row cost of a single lipgloss border edge.
	borderWidth = 1
	// modalChrome is the total horizontal cost of a bordered, 1x2-padded modal
	// box: 2 border columns + 2 padding columns.
	modalChrome = 2*borderWidth + 2
)

// innerWidth is the usable width inside a region framed by a single-column
// border on each side (dividers, panel content). Covers the `width - 2` idiom.
func innerWidth(w int) int {
	return w - 2*borderWidth
}

// modalContentWidth is the usable width inside a bordered+padded modal box.
// Covers the `w - 4` idiom.
func modalContentWidth(w int) int {
	return w - modalChrome
}

// fillHeight pads content with blank rows at the bottom so the result is exactly
// height rows of width cells, used so the footer pins to the bottom even when
// the body is short.
func fillHeight(content string, width, height int) string {
	return lipgloss.Place(width, height, lipgloss.Left, lipgloss.Top, content)
}
