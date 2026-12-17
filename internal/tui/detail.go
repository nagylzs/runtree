package tui

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
)

// tab is what is shown about the selected node, below its title and status
type tab int

const (
	tabTerminal tab = iota // the terminal, or the properties of a node that has none
	tabProperties
	tabLog
	tabDescription
	tabVars
	tabEnvs
	tabCount
)

const detailHeader = 2 // the names of the tabs, and an empty row

// detail is the tabs next to the terminal, as in the GUI. The tab stays when another node is selected.
type detail struct {
	tab     tab
	showAll bool // the properties

	// what is scrolled: it starts again for another node or tab
	node  *rt.Node
	shown tab
	top   int
	page  int  // the number of rows at the last draw
	end   bool // the log is followed

	names []tabName // in the header, for the mouse

	log logRows
}

// scroll scrolls by a number of rows, up when it is negative
func (d *detail) scroll(rows int) {
	if rows < 0 {
		d.end = false
	}
	d.top += rows // view limits it
}

// tabName is where the name of a tab is in the header
type tabName struct {
	tab      tab
	from, to int
}

// click shows the tab whose name is at a column
func (d *detail) click(x int) {
	for _, n := range d.names {
		if x >= n.from && x < n.to {
			d.tab = n.tab
			return
		}
	}
}

// view returns the rows of the tab. It must be called with the tree locked.
func (d *detail) view(n *rt.Node, w, h int) []string {
	if d.node != n || d.shown != d.tab {
		d.node, d.shown, d.top, d.end = n, d.tab, 0, d.tab == tabLog
	}
	d.log.update(n, w)

	var rows []string
	empty := ""
	vars, envs := nodeview.Assignments(n.Calculated.Vars), nodeview.Assignments(n.Calculated.Envs)
	description := strings.TrimSpace(n.Calculated.Description)
	switch d.tab {
	case tabProperties:
		rows = propertyRows(n, w, d.showAll)
	case tabLog:
		rows, empty = d.log.rows, "There are no events yet"
	case tabDescription:
		rows, empty = textRows(description, w), "The node has no description"
	case tabVars:
		rows, empty = textRows(strings.Join(vars, "\n"), w), "The node has no variables"
	case tabEnvs:
		rows, empty = textRows(strings.Join(envs, "\n"), w), "The node sets no environment variables"
	}
	if len(rows) == 0 {
		rows = []string{styleDim.Render(empty)}
	}

	d.page = max(h-detailHeader, 1)
	last := max(len(rows)-d.page, 0)
	if d.end || d.top >= last {
		d.top, d.end = last, d.tab == tabLog
	}
	d.top = max(d.top, 0)
	position := ""
	if last > 0 {
		position = styleDim.Render(fmt.Sprintf("%d%%", d.top*100/last))
	}

	labels := [tabCount]string{"Terminal", "Properties", "Log", "Description", "Vars", "Envs"}
	short := [tabCount]string{"Term", "Props", "Log", "Desc", "Vars", "Envs"}
	for t, count := range map[tab]int{tabLog: d.log.count, tabVars: len(vars), tabEnvs: len(envs)} {
		if count > 0 {
			text := fmt.Sprintf(" (%d)", count)
			labels[t], short[t] = labels[t]+text, short[t]+text
		}
	}
	has := [tabCount]bool{n.Type == rt.TypeRun, true, d.log.count > 0, description != "", len(vars) > 0, len(envs) > 0}
	var names string
	names, d.names = tabNames(labels, short, has, d.tab, w-5)
	header := split(names, position, w)
	return append([]string{header, ""}, rows[d.top:min(d.top+d.page, len(rows))]...)
}

// tabNames is the row of the tabs, the empty ones are gray. Where they do not fit, it has their short names, or only the
// one that is shown, then the places are nil.
func tabNames(labels, short [tabCount]string, has [tabCount]bool, shown tab, w int) (string, []tabName) {
	var names []string
	var places []tabName
	width := 0
	for t, label := range labels {
		places = append(places, tabName{tab(t), width, width + len(label) + 2})
		width += len(label) + 3
		switch {
		case tab(t) == shown:
			label = styleSelected.Render(" " + label + " ")
		case has[t]:
			label = " " + label + " "
		default:
			label = styleDim.Render(" " + label + " ")
		}
		names = append(names, label)
	}
	if width-1 > w {
		if labels != short {
			return tabNames(short, short, has, shown, w)
		}
		return names[shown] + styleDim.Render(fmt.Sprintf(" %d of %d", shown+1, tabCount)), nil
	}
	return strings.Join(names, " "), places
}

// textRows breaks a text to rows, without its control characters
func textRows(text string, w int) []string {
	var rows []string
	if text == "" {
		return nil
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = oneLine(strings.ReplaceAll(strings.TrimSuffix(line, "\r"), "\t", "    "))
		if line == "" {
			rows = append(rows, "")
		}
		rows = append(rows, wrap(line, w)...)
	}
	return rows
}

// logRows are the rows of the events of a node and the nodes below it. Only the new events are added at each draw.
type logRows struct {
	node  *rt.Node
	width int
	seq   uint64 // the last event that was checked
	date  string // of the last row
	count int    // of the events
	rows  []string
}

// update adds the new events. It must be called with the tree locked (the event log never waits for the tree).
func (l *logRows) update(n *rt.Node, w int) {
	if l.node != n || l.width != w || len(l.rows) > 3*rt.DefaultEventLogSize {
		*l = logRows{node: n, width: w}
	}
	for _, e := range n.Tree.EventLog().Since(l.seq) {
		l.seq = e.Seq
		if !nodeview.LogShows(e, n) {
			continue
		}
		l.count++
		if date := e.Time.Format("2006-01-02"); date != l.date {
			l.date = date
			l.rows = append(l.rows, styleDim.Render(date))
		}
		level := ""
		switch {
		case e.Level >= slog.LevelError:
			level = statusStyle(rt.StatusFailed).Render("ERROR ")
		case e.Level >= slog.LevelWarn:
			level = statusStyle(rt.StatusPaused).Render("WARN ")
		}
		label := ""
		if e.Node != nil && e.Node != n {
			label = styleTitle.Render(oneLine(e.Node.DisplayLabel())) + ": "
		}
		const timeWidth = 9
		l.rows = append(l.rows, named(styleDim.Render(e.Time.Format("15:04:05")), level+label+oneLine(e.Message),
			timeWidth, w)...)
	}
}
