package editor

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/devenjarvis/herdr-planeditor/internal/theme"
)

// The editor's presentation styles, composed from the design-system color roles
// in internal/theme. Lifted from refrain's internal/tui/theme.go, reduced to the
// roles this editor actually renders. Never redefine a hex here — add the role
// in internal/theme.
var (
	// ColorPrimary/etc. alias the theme roles so the styles below read
	// unqualified, matching refrain's bridge.
	ColorPrimary   = theme.ColorPrimary
	ColorSecondary = theme.ColorSecondary
	ColorSuccess   = theme.ColorSuccess
	ColorWarning   = theme.ColorWarning
	ColorError     = theme.ColorError
	ColorMuted     = theme.ColorMuted
)

var (
	// StyleTitle is the bold primary "PLAN" title.
	StyleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary)

	// StyleSubtle is muted secondary text (hints, dividers, fold glyphs).
	StyleSubtle = lipgloss.NewStyle().
			Foreground(ColorMuted)

	// StyleSuccess is the "saved" confirmation.
	StyleSuccess = lipgloss.NewStyle().
			Foreground(ColorSuccess)

	// StyleError is the inline error line.
	StyleError = lipgloss.NewStyle().
			Foreground(ColorError)

	// StyleWarning is the "● unsaved" indicator.
	StyleWarning = lipgloss.NewStyle().
			Foreground(ColorWarning)

	// StyleActive highlights the active affordance (selected fold glyph, key hints).
	StyleActive = lipgloss.NewStyle().
			Foreground(ColorSecondary)
)
