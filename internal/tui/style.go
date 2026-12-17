package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/rt"
)

// The colors are from the 16 colors of the terminal, so they fit its dark or light theme, except the gray: it can be read
// on both. (Many terminals do not show faint text, and bright black is the background in some themes.)
var (
	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleDim      = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleSelected = lipgloss.NewStyle().Reverse(true)
	styleOther    = styleDim.Reverse(true)                                                                // the selected node, when the tree has no focus
	styleBar      = lipgloss.NewStyle().Foreground(lipgloss.Color("16")).Background(lipgloss.Color("37")) // see bar; not from the theme
	styleMessage  = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
)

// statusMarks and statusColors show the status of the nodes in the tree, the marks are different without colors too. The
// blue and the magenta are the bright ones: the others are hard to read on a dark background, e.g. in Windows Terminal.
var (
	statusMarks = map[rt.Status]string{rt.StatusWaiting: "·", rt.StatusFrozen: "*", rt.StatusRunning: "●",
		rt.StatusSuccess: "✓", rt.StatusFailed: "✗", rt.StatusSkipped: "-", rt.StatusPaused: "!"}
	statusColors = map[rt.Status]string{rt.StatusWaiting: "", rt.StatusFrozen: "13", rt.StatusRunning: "12",
		rt.StatusSuccess: "2", rt.StatusFailed: "1", rt.StatusSkipped: "", rt.StatusPaused: "3"}
)

func statusStyle(st rt.Status) lipgloss.Style {
	s := lipgloss.NewStyle()
	if c := statusColors[st]; c != "" {
		s = s.Foreground(lipgloss.Color(c))
	}
	return s.Bold(st == rt.StatusFailed || st == rt.StatusPaused)
}

// underline underlines a whole row, with its spaces and its styled parts
func underline(row string) string {
	const on, off = "\x1b[4m", "\x1b[24m"
	return on + strings.ReplaceAll(row, ansi.ResetStyle, ansi.ResetStyle+on) + off
}

// fit cuts or pads a styled row to the width
func fit(row string, w int) string {
	if n := ansi.StringWidth(row); n < w {
		return row + strings.Repeat(" ", w-n)
	} else if n > w {
		return ansi.Truncate(row, w, "") // it keeps the escape sequences, also the resets at the end
	}
	return row
}

// split puts two texts on the sides of a row of width w, the left one is cut when they do not fit
func split(left, right string, w int) string {
	room := w - ansi.StringWidth(right)
	if right != "" {
		room--
	}
	if room < 1 {
		return fit(ansi.Truncate(left, w, "…"), w)
	}
	row := fit(ansi.Truncate(left, room, "…"), room)
	if right != "" {
		row += " " + right
	}
	return row
}
