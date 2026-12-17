package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// barItem is an item of the menu in the status line: a key and what it does. It can be clicked too.
type barItem struct {
	key   string // or two, one after the other
	label string
	run   func(m *model) tea.Cmd

	from, to int // its columns at the last draw
}

// keyItem is an item that does what a key does in the tree
func keyItem(key, label, k string) barItem {
	return barItem{key: key, label: label, run: func(m *model) tea.Cmd { return m.treeKey(k) }}
}

// barItems returns the items for what has the focus now, the most important ones first. The ones at the end are left out
// when they do not fit, except the one for the list of the keys.
func (m *model) barItems() []barItem {
	zoom := "Full screen"
	if m.zoom {
		zoom = "Split"
	}
	if m.inTerm {
		leave := func(m *model) tea.Cmd { m.focusTerminal(false); return nil }
		items := []barItem{{key: keyLabel(m.focusKey), label: "Tree", run: leave}}
		if m.terms.exited(m.sel) {
			items[0].key = "Esc"
			items = append(items, barItem{key: "s", label: "Save", run: func(m *model) tea.Cmd { m.saveTerminal(); return nil }})
		}
		if m.w >= minSplitWidth { // z alone would go to the process
			items = append(items, barItem{key: items[0].key + " z", label: zoom, run: func(m *model) tea.Cmd { m.toggleZoom(); return nil }})
		}
		return items
	}
	var items []barItem
	switch {
	case m.detail.tab != tabTerminal:
		items = []barItem{keyItem("Esc", "Back", "esc"), keyItem("Tab", "Next", "tab")}
		if m.detail.tab == tabProperties {
			items = append(items, keyItem("a", "All", "a"))
		}
	case !m.nav.wholeTree():
		items = []barItem{keyItem("Esc", "Tree", "esc"), keyItem("Enter", "Terminal", "enter")}
	default:
		items = []barItem{keyItem("Enter", "Terminal", "enter")}
	}
	items = append(items, keyItem("o", "Operations", "o"))
	if m.w >= minSplitWidth {
		items = append(items, keyItem("z", zoom, "z"))
	}
	items = append(items, keyItem("/", "Search", "/"))
	if m.detail.tab == tabTerminal {
		items = append(items, keyItem("Tab", "Details", "tab"))
	}
	return append(items, keyItem("v", "Lists", "v"), keyItem("q", "Quit", "q"), keyItem("m", "Mouse", "m"),
		keyItem("?", "Keys", "?"))
}

// bar returns the menu of the status line, from column x, at most w wide. The places of its items are kept for the mouse.
func (m *model) bar(x, w int) string {
	m.barShown = nil
	items := m.barItems()
	texts := make([]string, len(items))
	widths := make([]int, len(items))
	for i, it := range items {
		texts[i] = styleTitle.Render(it.key) + styleBar.Render(" "+it.label+" ")
		widths[i] = ansi.StringWidth(texts[i])
	}
	last := len(items) - 1
	kept := 0 // the room for the last one
	if items[last].key == "?" {
		kept = widths[last] + 1
	}
	var shown []string
	end := x + w
	for i, it := range items {
		room := end - x
		if i < last {
			room -= kept
		}
		if widths[i] > room {
			continue
		}
		it.from, it.to = x, x+widths[i]
		x = it.to + 1
		m.barShown = append(m.barShown, it)
		shown = append(shown, texts[i])
	}
	return strings.Join(shown, " ")
}

// stoppingText tells what runtree-tui waits for while it quits. It moves, so that it is clear that something happens. It
// must be called with the tree locked.
func (m *model) stoppingText() string {
	since := time.Since(m.stopSince)
	spinner := string(`|/-\`[int(since/spinInterval)%4])
	text := fmt.Sprintf("%s Stopping (%d s), ", spinner, int(since.Seconds()))
	if running := m.running(); len(running) > 0 {
		return text + "waiting for: " + strings.Join(running, ", ")
	}
	return text + "closing the connections" // the clients wait for the end of the output
}

func spin() tea.Cmd { return tea.Tick(spinInterval, func(time.Time) tea.Msg { return spinMsg{} }) }
