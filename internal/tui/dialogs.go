package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/signal"
	"github.com/nagylzs/runtree/internal/vterm"
)

// dialog is shown in the place of the terminal, it gets all the keys until it is closed
type dialog interface {
	// key handles a key. It returns the dialog that is shown after it: itself, another one, or nil.
	key(m *model, k string) (dialog, tea.Cmd)
	view(m *model, w, h int) []string
}

// menu is a list of choices, below an optional text
type menu struct {
	title string
	text  string
	items []menuItem
	sel   int

	first, top, shown int // the row of the first item that is shown, its index, and their number (for the mouse)
}

type menuItem struct {
	key     string // it chooses the item at once
	label   string
	detail  string
	checked *bool // a checkbox: it is toggled, and the menu stays open (or run returns another one)
	run     func(m *model) dialog
}

func (d *menu) key(m *model, k string) (dialog, tea.Cmd) {
	switch k {
	case "up", "shift+tab":
		d.sel = max(d.sel-1, 0)
		return d, nil
	case "down", "tab":
		d.sel = min(d.sel+1, len(d.items)-1)
		return d, nil
	case "home", "pgup":
		d.sel = 0
		return d, nil
	case "end", "pgdown":
		d.sel = len(d.items) - 1
		return d, nil
	case "esc", "q", "ctrl+c":
		return nil, nil
	case "enter", "space":
		return d.choose(m, d.sel), nil
	}
	if i := slices.IndexFunc(d.items, func(it menuItem) bool { return it.key != "" && it.key == k }); i >= 0 {
		return d.choose(m, i), nil
	}
	return d, nil
}

func (d *menu) click(m *model, row int) dialog {
	i := row - d.first
	if i < 0 || i >= d.shown {
		return d
	}
	d.sel = d.top + i
	return d.choose(m, d.sel)
}

func (d *menu) choose(m *model, i int) dialog {
	it := d.items[i]
	if it.checked != nil {
		*it.checked = !*it.checked
		if it.run != nil {
			return it.run(m)
		}
		return d
	}
	if it.run == nil {
		return nil
	}
	return it.run(m)
}

func (d *menu) view(_ *model, w, h int) []string {
	rows := append([]string{styleTitle.Render(d.title), ""}, wrap(d.text, w)...)
	room := max(h-len(rows)-2, 1) // for the items
	var detail []string
	top := max(min(d.sel-room/2, len(d.items)-room), 0)
	d.first, d.top, d.shown = len(rows), top, min(room, len(d.items)-top)
	for i := top; i < top+d.shown; i++ {
		it := d.items[i]
		s := "  "
		if it.key != "" {
			s = it.key + " "
		}
		if it.checked != nil {
			if *it.checked {
				s += "[x] "
			} else {
				s += "[ ] "
			}
		}
		s += it.label
		if i == d.sel {
			s = styleSelected.Render(" " + s + " ")
		} else {
			s = " " + s + " "
		}
		if it.detail != "" {
			s += " " + styleDim.Render(it.detail)
		}
		cut := ansi.Truncate(s, w, "…")
		rows = append(rows, cut)
		if i == d.sel && cut != s {
			detail = wrap(it.detail, w) // the whole text, below the items
		}
	}
	rows = append(rows, "", styleDim.Render("↑↓ select   Enter choose   Esc cancel"))
	if detail != nil {
		rows = append(append(rows, ""), detail...)
	}
	return rows
}

// opKeys are the keys of the operations in the menu, the upper case ones are for all the nodes below
var opKeys = map[rt.NodeOp]string{rt.OpRun: "r", rt.OpSignal: "s", rt.OpFreeze: "f", rt.OpThaw: "t", rt.OpSkip: "k",
	rt.OpSuccess: "y", rt.OpFail: "n", rt.OpResetToWaiting: "w"}

// newOpMenu returns the menu of the operations that are allowed on the node now, or nil when there are none
func newOpMenu(node *rt.Node) *menu {
	node.RLockTree("newOpMenu")
	defer node.RUnlockTree()
	d := &menu{title: "Operations: " + node.DisplayLabel()}
	rerun := rt.StatusFinished(node.Status)
	for _, recursive := range []bool{false, true} {
		allowed := node.AllowedManualOps(true, recursive)
		for _, op := range nodeview.ManualOps {
			if _, ok := allowed[op]; !ok {
				continue
			}
			it := menuItem{key: opKeys[op], label: nodeview.OpLabel(op, rerun)}
			_, it.detail, _ = strings.Cut(nodeview.OpTooltip(op, rerun, recursive), ": ")
			if recursive {
				it.key = strings.ToUpper(it.key)
				it.label += " all"
			}
			it.run = func(m *model) dialog { return m.startOp(node, op, recursive) }
			d.items = append(d.items, it)
		}
	}
	if len(d.items) == 0 {
		return nil
	}
	return d
}

// startOp performs an operation, or returns the dialog that asks for its details
func (m *model) startOp(node *rt.Node, op rt.NodeOp, recursive bool) dialog {
	if op == rt.OpSignal {
		return newSignalMenu(node, recursive)
	}
	if info := nodeview.PlanUnprovide(node, op, recursive); info != nil {
		return newUnprovideMenu(node, op, recursive, info)
	}
	m.performOp(node, op, recursive, nil)
	return nil
}

func (m *model) performOp(node *rt.Node, op rt.NodeOp, recursive bool, args *rt.OpArgs) {
	if err := nodeview.PerformOp(node, op, recursive, args); err != nil {
		m.show(err.Error())
	}
}

// commonSignals are the first ones in the menu of the signals
var commonSignals = []string{"SIGINT", "SIGTERM", "SIGKILL", "SIGHUP"}

func newSignalMenu(node *rt.Node, recursive bool) dialog {
	var names, others []string
	for _, name := range commonSignals {
		if _, ok := signal.Signals[name]; ok {
			names = append(names, name)
		}
	}
	for name := range signal.Signals {
		if !slices.Contains(names, name) {
			others = append(others, name)
		}
	}
	slices.Sort(others)
	details := map[string]string{"SIGINT": "like Ctrl+C", "SIGTERM": "asks the process to exit",
		"SIGKILL": "the process cannot refuse it"}
	d := &menu{title: "Send a signal to the process"}
	if recursive {
		d.title = "Send a signal to all the processes below"
	}
	for _, name := range append(names, others...) {
		d.items = append(d.items, menuItem{label: name, detail: details[name], run: func(m *model) dialog {
			nodeview.SendSignal(node, name, recursive, m.show)
			return nil
		}})
	}
	return d
}

// newUnprovideMenu asks which of the provided resources the operation unprovides. Cancel is selected first, so that an
// accidental Enter does not do anything.
func newUnprovideMenu(node *rt.Node, op rt.NodeOp, recursive bool, info *nodeview.UnprovideInfo) dialog {
	d := &menu{title: info.Title, text: info.Question + "\n"}
	if len(info.Running) > 0 {
		d.text += "These nodes are running, they will not be reset: " + strings.Join(info.Running, ", ") + "\n"
	}
	d.text += "\nUnprovide:"
	checked := make([]bool, len(info.Resources))
	for i, r := range info.Resources {
		checked[i] = true
		d.items = append(d.items, menuItem{label: r.Name, detail: r.Details, checked: &checked[i]})
	}
	d.sel = len(d.items)
	d.items = append(d.items, menuItem{label: "Cancel"}, menuItem{label: info.Button, run: func(m *model) dialog {
		var args *rt.OpArgs // nil: all of them
		if slices.Contains(checked, false) {
			args = &rt.OpArgs{Unprovide: []string{}}
			for i, r := range info.Resources {
				if checked[i] {
					args.Unprovide = append(args.Unprovide, r.Name)
				}
			}
		}
		// the tree may have changed since the dialog was opened, PerformOp checks everything again
		m.performOp(node, op, recursive, args)
		return nil
	}})
	return d
}

// quitDialog asks for a confirmation while there are unfinished nodes. The user must type the result of an addition, so
// that runtree is not closed by accident (e.g. by text that was meant for a terminal).
type quitDialog struct {
	a, b   int
	answer string
	wrong  bool // the last answer
}

func newQuitDialog() *quitDialog {
	return &quitDialog{a: rand.IntN(90) + 10, b: rand.IntN(90) + 10}
}

func (d *quitDialog) key(m *model, k string) (dialog, tea.Cmd) {
	switch {
	case k == "esc" || k == "ctrl+c":
		return nil, nil
	case k == "backspace":
		d.answer = d.answer[:max(len(d.answer)-1, 0)]
	case k == "enter":
		if d.answer == strconv.Itoa(d.a+d.b) || len(m.unfinished()) == 0 {
			return nil, m.stop(0)
		}
		d.wrong, d.answer = d.answer != "", ""
	case len(k) == 1 && k >= "0" && k <= "9" && len(d.answer) < 4:
		d.answer += k
		d.wrong = false
	}
	return d, nil
}

func (d *quitDialog) view(m *model, w, h int) []string {
	counts := m.unfinished()
	rows := []string{styleTitle.Render("Quit runtree-tui"), ""}
	if len(counts) == 0 {
		return append(rows, wrap("All nodes are finished, nothing will be terminated.\n\nEnter: quit   Esc: stay", w)...)
	}
	text := "These run nodes are not finished successfully."
	if counts[rt.StatusRunning] > 0 {
		text = "These run nodes are not finished successfully, and the running processes will be terminated."
	}
	rows = append(rows, wrap(text, w)...)
	var short []string
	for st := rt.StatusWaiting; st <= rt.StatusPaused; st++ {
		if n := counts[st]; n > 0 {
			rows = append(rows, fmt.Sprintf("  %4d %s", n, statusStyle(st).Render(rt.StatusName(st))))
			short = append(short, fmt.Sprintf("%d %s", n, rt.StatusName(st)))
		}
	}
	rows = append(rows, "")
	question := wrap(fmt.Sprintf("To quit, answer this: how much is %d + %d?", d.a, d.b), w)
	input := "> " + d.answer + "█"
	if d.wrong {
		input += styleMessage.Render("  Wrong answer, try again")
	}
	question = append(question, input)
	end := []string{"", styleDim.Render("Enter quit   Esc stay")}
	if len(rows)+len(question)+len(end) > h { // in a small window the question is more important
		rows, end = wrap("Quit? Not finished: "+strings.Join(short, ", "), w), end[1:]
		rows = rows[:min(len(rows), max(h-len(question)-len(end), 0))]
	}
	return append(append(rows, question...), end...)
}

// pasteDialog shows a text with line breaks before it is pasted into a terminal. Enter does not paste it, because the
// user may press it right after pasting.
type pasteDialog struct {
	term *vterm.Terminal
	text string // see vterm.CleanPaste
}

func (d *pasteDialog) key(_ *model, k string) (dialog, tea.Cmd) {
	switch k {
	case "y", "Y": // with CapsLock too
		d.term.ScrollToEnd()
		d.term.Paste(d.text)
		return nil, nil
	case "esc", "n", "ctrl+c":
		return nil, nil
	}
	return d, nil
}

func (d *pasteDialog) view(_ *model, w, h int) []string {
	lines := strings.Split(strings.TrimSuffix(d.text, "\r"), "\r")
	rows := append([]string{styleTitle.Render("Confirm paste"), ""}, wrap(fmt.Sprintf("The text to paste has %d line(s). "+
		"Pasting it into a shell can run commands, immediately or when the running command finishes.", len(lines)), w)...)
	rows = append(rows, "")
	end := []string{"", "y paste   Esc cancel"}
	if h-len(rows)-len(end) < 2 { // in a small window the keys and the text are more important
		rows = []string{styleTitle.Render(ansi.Truncate(fmt.Sprintf("Confirm paste: %d line(s)", len(lines)), w, "…"))}
		end = end[1:]
	}
	room := max(h-len(rows)-len(end), 1) // for the text
	for i, line := range lines {
		if i == room-1 && len(lines) > room {
			rows = append(rows, styleDim.Render(fmt.Sprintf("... and %d more lines", len(lines)-i)))
			break
		}
		rows = append(rows, "  "+ansi.Truncate(strings.ReplaceAll(line, "\t", "    "), max(w-2, 1), "…"))
	}
	return append(rows, end...)
}

// helpDialog lists the keys, it can be scrolled in a small window
type helpDialog struct{ top int }

func (d *helpDialog) key(_ *model, k string) (dialog, tea.Cmd) {
	switch k {
	case "up", "k", "pgup":
		d.top--
	case "down", "j", "pgdown":
		d.top++
	default:
		return nil, nil
	}
	return d, nil
}

func (d *helpDialog) view(m *model, w, h int) []string {
	focus := keyLabel(m.focusKey)
	var rows []string
	for _, k := range [][2]string{
		{"↑ ↓  j k", "select a node (Home, End, Ctrl+B, Ctrl+F: faster)"},
		{"← →  h l", "collapse and expand"},
		{"Enter  " + focus, "type into the terminal of the node"},
		{focus, "leave the terminal (the other keys go to the process)"},
		{"s", "in the terminal, after the process has exited: save its text"},
		{"o  Space", "the operations of the node"},
		{"Tab  1-6", "terminal, properties, log, description, vars, envs"},
		{"a", "show all the properties, or the important ones"},
		{"/", "search the nodes: word -word \"two words\""},
		{"!  x", "list the paused, the failed nodes"},
		{"v", "all the lists"},
		{"Esc", "back to the terminal, then to the whole tree"},
		{"PgUp PgDn", "scroll the terminal or the tab (with Shift while typing into it)"},
		{"m", "let the mouse select text, or use it here again"},
		{"z", "full screen: the terminal without the tree, or both again"},
		{"q  Ctrl+C", "quit"},
	} {
		rows = append(rows, named(k[0], k[1], 16, w)...)
	}
	var marks []string
	for st := rt.StatusWaiting; st <= rt.StatusPaused; st++ {
		marks = append(marks, statusStyle(st).Render(statusMarks[st]+"\u00a0"+rt.StatusName(st)))
	}
	rows = append(append(rows, ""), wrap(strings.Join(marks, "  "), w)...)
	room := max(h-3, 1)
	d.top = max(min(d.top, len(rows)-room), 0)
	hint := "Press a key to close this"
	if len(rows) > room {
		hint = "↑↓ scroll   Esc close"
		rows = rows[d.top : d.top+room]
	}
	return append(append([]string{styleTitle.Render("Keys")}, rows...), "", styleDim.Render(hint))
}

// named returns the rows of a text after its name, in two columns
func named(name, text string, nameWidth, w int) []string {
	var rows []string
	name = fit(name, nameWidth)
	for _, line := range wrap(text, w-nameWidth) {
		rows = append(rows, name+line)
		name = strings.Repeat(" ", nameWidth)
	}
	return rows
}

// wrap breaks the lines of a text to the width, an empty text has no lines
func wrap(text string, w int) []string {
	if text == "" {
		return nil
	}
	return strings.Split(ansi.Wrap(text, max(w, 1), ""), "\n")
}
