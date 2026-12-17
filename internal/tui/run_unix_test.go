//go:build !windows

package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/vterm"
)

// outer is the process in the terminal of the test: runtree-tui
type outer struct{ input *io.PipeWriter }

func (o outer) Type(b []byte) error   { _, err := o.input.Write(b); return err }
func (o outer) Resize(int, int) error { return nil }

// ttyWriter writes to a terminal as a tty does: LF becomes CR LF. Bubble Tea expects it when its input is not a tty.
type ttyWriter struct{ term *vterm.Terminal }

func (w ttyWriter) Write(p []byte) (int, error) {
	_, _ = w.term.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n")))
	return len(p), nil
}

var ranInTerminal bool

// The whole program runs in a terminal (the one of vterm), and the user types into the shell of a node
func TestRunInTerminal(t *testing.T) {
	if ranInTerminal { // go test -count
		t.Skip("quitting stops the local runner of this process, it cannot be started again")
	}
	ranInTerminal = true
	setProcessEnv()
	m := newTestModel(t, `
tree:
  title: Shells
  expanded: true
  par:
    - {title: Echo, args: ["sh", "-c", "echo the output"]}
    - {title: Shell, args: ["sh", "-c", "read x; echo \"got [$x] on $TERM\"; exit 3"]}
    - {title: Sleep, args: ["sleep", "1000"]}
`, 100, 12)
	m.started = false // the program starts the tree

	term := vterm.New(100, 12, func() {})
	defer term.Close()
	input, w := io.Pipe()
	term.Attach(outer{w})
	p := tea.NewProgram(m, tea.WithInput(input), tea.WithOutput(ttyWriter{term}), tea.WithWindowSize(100, 12),
		tea.WithoutSignalHandler(), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()

	text := func() string {
		rows, _ := term.View(12)
		return ansi.Strip(strings.Join(rows, "\n"))
	}
	wait := func(want string) string {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if s := text(); strings.Contains(s, want) {
				return s
			}
		}
		s := text()
		p.Kill()
		t.Fatalf("no %q on the screen:\n%s", want, s)
		return ""
	}
	typeText := func(s string) {
		for _, r := range s {
			term.SendKey(vterm.Key{Code: r, Text: string(r)})
		}
	}
	enter := vterm.Key{Code: tea.KeyEnter}

	wait("✓ Echo")
	typeText("j")
	wait("the output")
	typeText("j")
	wait("Shell Run")
	term.SendKey(enter)
	wait("TERMINAL")
	typeText("qű")
	term.SendKey(enter)
	wait("got [qű] on xterm-256color")
	wait("✗ 1 failed")
	term.SendKey(vterm.Key{Code: 'g', Mod: tea.ModCtrl})
	wait("? Keys")
	typeText("q")
	s := wait("how much is")
	var a, b int
	_, s, _ = strings.Cut(s, "how much is ")
	for _, r := range s[:2] {
		a = a*10 + int(r-'0')
	}
	for _, r := range s[5:7] {
		b = b*10 + int(r-'0')
	}
	sum := a + b
	typeText(strings.TrimLeft(string([]rune{rune('0' + sum/100), rune('0' + sum/10%10), rune('0' + sum%10)}), "0"))
	term.SendKey(enter)
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		p.Kill()
		t.Fatal("it did not exit")
	}
	m.tree.RLock("test")
	defer m.tree.RUnlock()
	for _, n := range m.tree.Nodes {
		if rt.StatusActive(n.Status) {
			t.Errorf("%s still runs", n.DisplayLabel())
		}
	}
}
