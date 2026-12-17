package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/nagylzs/runtree/internal/rt"
)

const detailTree = `
tree:
  title: Upgrade
  expanded: true
  par:
    - id: web
      title: web
      description: "First line\n\n\tsecond \e[31mline\n"
      vars: {host: web01, port: 22}
      envs: {STAGE: dev}
      args: ["true"]
      timeout: 10s
    - {id: other, title: other, args: ["true"]}
`

// nodePane returns the rows about the selected node, next to the tree
func nodePane(t *testing.T, m *model) string {
	t.Helper()
	var rows []string
	for _, r := range screen(t, m)[:m.h-footerRows] {
		_, right, _ := strings.Cut(r, "│")
		rows = append(rows, right)
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

func TestDetailTabs(t *testing.T) {
	m := newTestModel(t, detailTree, 120, 20)
	press(t, m, "down")
	for _, c := range []struct{ key, want, not string }{
		{"tab", "Settings      timeout 10s", "Children"}, // the properties
		{"a", "Success codes", "Settings"},
		{"a", "Settings", "Success codes"},
		{"tab", "There are no events yet", ""},
		{"tab", "First line\n\n    second  [31mline", "\x1b"},
		{"tab", "host=\"web01\"\nport=\"22\"", "STAGE"},
		{"tab", "STAGE=\"dev\"", "host="},
		{"shift+tab", "host=\"web01\"", "STAGE=\"dev\""},
		{"6", "STAGE=\"dev\"", "host="},
	} {
		press(t, m, c.key)
		if got := nodePane(t, m); !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("after %s:\n%s\nwant %q, not %q", c.key, got, c.want, c.not)
		}
	}
	if got := nodePane(t, m); !strings.Contains(got, "Vars (2)") || !strings.Contains(got, "Envs (1)") {
		t.Errorf("the names of the tabs:\n%s", got)
	}

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	if got := nodePane(t, m); !strings.Contains(got, "Term   Props   Log   Desc   Vars (2)   Envs (1)") {
		t.Errorf("the short names of the tabs:\n%s", got)
	}

	// the tab stays for another node, Esc and Enter go back to the terminal
	press(t, m, "down")
	if got := nodePane(t, m); !strings.Contains(got, "The node sets no environment variables") {
		t.Errorf("the other node:\n%s", got)
	}
	press(t, m, "esc")
	if m.detail.tab != tabTerminal {
		t.Error("Esc did not leave the tab")
	}
	addTerminal(m, m.sel, "$ ")
	press(t, m, "3", "enter")
	if m.detail.tab != tabTerminal || !m.inTerm {
		t.Error("Enter did not go to the terminal")
	}
	press(t, m, "ctrl+g", "tab", "shift+tab", "shift+tab")
	if m.detail.tab != tabEnvs {
		t.Errorf("tab %d is shown", m.detail.tab)
	}
}

// The log follows its end until it is scrolled up
func TestLogTab(t *testing.T) {
	m := newTestModel(t, detailTree, 120, 14)
	web := node(t, m, "web")
	addEvents := func() {
		for range 10 {
			m.startOp(web, rt.OpFreeze, false)
			m.startOp(web, rt.OpThaw, false)
		}
		m.Update(changedMsg{})
	}
	d := &m.detail
	atEnd := func() bool { return d.top == len(d.log.rows)-d.page }
	addEvents()
	press(t, m, "3")
	got := nodePane(t, m)
	count := d.log.count
	if count < 20 || !strings.Contains(got, fmt.Sprintf("Log (%d)", count)) || !strings.Contains(got, " web: ") ||
		!strings.Contains(got, "100%") || !atEnd() {
		t.Errorf("the log of the root, %d events:\n%s", count, got)
	}
	press(t, m, "pgup")
	nodePane(t, m)
	top := d.top
	addEvents()
	if nodePane(t, m); d.top != top || d.log.count != 2*count {
		t.Errorf("scrolled up, it went from %d to %d with %d events", top, d.top, d.log.count)
	}
	for range 100 {
		press(t, m, "pgdown")
		nodePane(t, m)
	}
	addEvents()
	if nodePane(t, m); !atEnd() || d.log.count != 3*count {
		t.Errorf("it does not follow the end: row %d of %d", d.top, len(d.log.rows))
	}
	for range 100 {
		press(t, m, "pgup")
	}
	if got := nodePane(t, m); d.top != 0 || !strings.Contains(got, "0%") {
		t.Errorf("the start:\n%s", got)
	}

	press(t, m, "down") // its own events are without its title
	if got := nodePane(t, m); strings.Contains(got, " web: ") || d.log.count == 0 || !atEnd() {
		t.Errorf("the log of the node:\n%s", got)
	}
	press(t, m, "down")
	if got := nodePane(t, m); !strings.Contains(got, "no events") {
		t.Errorf("the log of the other node:\n%s", got)
	}
}

// A narrow window shows the tab in the place of the tree
func TestDetailNarrow(t *testing.T) {
	m := newTestModel(t, detailTree, 40, 8)
	press(t, m, "down", "tab")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "Props  2 of 6") || strings.Contains(got, "other") {
		t.Errorf("the properties:\n%s", got)
	}
	for range tabCount { // every tab fits the window, see screen
		press(t, m, "tab", "pgdown", "pgdown")
		screen(t, m)
	}
	press(t, m, "/")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "other") {
		t.Errorf("the search does not show the tree:\n%s", got)
	}
	for _, size := range [][2]int{{1, 1}, {10, 3}, {60, 4}, {61, 30}} {
		for tab := range tabCount {
			m.w, m.h, m.detail.tab = size[0], size[1], tab
			m.Update(changedMsg{})
			screen(t, m)
		}
	}
}

// The last row of the header is underlined from its first character to the last one, no other row is
func TestHeaderLine(t *testing.T) {
	sgr := regexp.MustCompile(`^\x1b\[([0-9;]*)m`)
	for _, size := range [][2]int{{80, 12}, {50, 5}} {
		m := newTestModel(t, detailTree, size[0], size[1])
		press(t, m, "down")
		addTerminal(m, m.sel, "$ ")
		press(t, m, "enter")
		for i, row := range strings.Split(m.View().Content, "\n") {
			underlined, on := 0, false
			for row != "" {
				if c := sgr.FindStringSubmatch(row); c != nil {
					switch c[1] {
					case "", "0", "24":
						on = false
					case "4":
						on = true
					}
					row = row[len(c[0]):]
					continue
				}
				_, n := utf8.DecodeRuneInString(row)
				if row = row[n:]; on {
					underlined++
				}
			}
			want := 0
			if i == headerRows-1 {
				want, _ = m.terminalSize()
			}
			if underlined != want {
				t.Errorf("%v: %d characters of row %d are underlined, want %d", size, underlined, i, want)
			}
		}
	}
}
