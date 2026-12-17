package vterm

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// process records what the terminal sends
type process struct {
	lock  sync.Mutex
	input string
	sizes []string
	block chan struct{} // when it is set, Type waits for it
}

func (p *process) Type(b []byte) error {
	if p.block != nil {
		<-p.block
	}
	p.lock.Lock()
	defer p.lock.Unlock()
	p.input += string(b)
	return nil
}

func (p *process) Resize(w, h int) error {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.sizes = append(p.sizes, fmt.Sprintf("%dx%d", w, h))
	return nil
}

func (p *process) get() (string, string) {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.input, strings.Join(p.sizes, " ")
}

func (p *process) clear() {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.input = ""
}

func (p *process) waitInput(t *testing.T, want string) {
	t.Helper()
	var got string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if got, _ = p.get(); got == want {
			return
		}
	}
	t.Errorf("the input is %q, want %q", got, want)
}

func newTerminal(t *testing.T, w, h int) (*Terminal, *process) {
	term, p := New(w, h, func() {}), &process{}
	term.Attach(p)
	t.Cleanup(func() { _ = term.Close() })
	return term, p
}

func write(term *Terminal, s string) { _, _ = term.Write([]byte(s)) }

// text is the view of the terminal without the styles and the blank rows at the end
func text(term *Terminal, h int) string {
	rows, _ := term.View(h)
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = strings.TrimRight(ansi.Strip(r), " ")
	}
	return strings.TrimRight(strings.Join(lines, "|"), "|")
}

func expect(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func TestSendKey(t *testing.T) {
	for _, c := range []struct {
		name string
		key  Key
		want string
	}{
		{"no character", Key{}, ""},
		{"NUL text", Key{Code: cvt.KeyLeftShift, Text: "\x00"}, ""},
		{"Shift", Key{Code: cvt.KeyLeftShift, Mod: cvt.ModShift}, ""},
		{"Ctrl", Key{Code: cvt.KeyLeftCtrl}, ""},
		{"AltGr", Key{Code: cvt.KeyRightAlt}, ""},
		{"CapsLock", Key{Code: cvt.KeyCapsLock}, ""},
		{"Enter", Key{Code: cvt.KeyEnter}, "\r"},
		{"Enter with CapsLock", Key{Code: cvt.KeyEnter, Mod: uv.ModCapsLock}, "\r"},
		{"Up with NumLock", Key{Code: cvt.KeyUp, Mod: uv.ModNumLock}, "\x1b[A"},
		{"Ctrl+C", Key{Code: 'c', Mod: cvt.ModCtrl}, "\x03"},
		{"Ctrl+C with CapsLock", Key{Code: 'c', Mod: cvt.ModCtrl | uv.ModCapsLock}, "\x03"},
		{"Ctrl+Space", Key{Code: cvt.KeySpace, Mod: cvt.ModCtrl}, "\x00"},
		{"W", Key{Code: 'w', Text: "W", Mod: cvt.ModShift}, "W"},
		{"ű", Key{Code: 'ű', Text: "ű"}, "ű"},
	} {
		t.Run(c.name, func(t *testing.T) {
			term, p := newTerminal(t, 40, 10)
			term.SendKey(c.key)
			term.SendKey(Key{Code: '.', Text: "."}) // the end of the input
			p.waitInput(t, c.want+".")
		})
	}
}

// The input waits for the process, and the terminal answers its questions
func TestInput(t *testing.T) {
	term, p := New(40, 10, func() {}), &process{}
	defer term.Close()
	term.SendKey(Key{Code: 'a', Text: "a"})
	write(term, "ab\x1b[6n") // where is the cursor?
	term.Attach(p)
	p.waitInput(t, "a\x1b[1;3R")
	p.clear()
	term.Paste("x\ny\r\nz")
	p.waitInput(t, "x\ry\rz")
	p.clear()
	term.Paste("\x00Pasted\x00: \x00C\x00:\x00\\\x00X\t\x00@ űÁ") // as Windows sends it
	p.waitInput(t, "Pasted: C:\\X\t@ űÁ")
	p.clear()
	write(term, "\x1b[?2004h")
	term.Paste("z\x1b[201~rm -rf\n")
	p.waitInput(t, "\x1b[200~z[201~rm -rf\r\x1b[201~")
}

func TestCleanPaste(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"LF", "a\nb\n\nc\n", "a\rb\r\rc\r"},
		{"CR", "a\rb\r\rc\r", "a\rb\r\rc\r"},
		{"CR LF", "a\r\nb\r\n\r\nc\r\n", "a\rb\r\rc\r"},
		{"CR on Windows", "a\n\x00B\n\nc\n", "a\rB\r\rc\r"},
		{"LF on Windows", "a\x00\nb\x00\n\x00\nc\x00\n", "a\rb\r\rc\r"},
		{"CR LF on Windows", "a\n\x00\nb\n\x00\n\n\x00\nc\n\x00\n", "a\rb\r\rc\r"},
		{"control characters", "\x1b[31ma\tb\x7f\x03\u009b", "[31ma\tb"},
	} {
		expect(t, c.name, CleanPaste(c.text), c.want)
		expect(t, c.name+" twice", CleanPaste(c.want), c.want)
	}
}

// A process that does not read its input does not stop its output
func TestBlockedInput(t *testing.T) {
	p := &process{block: make(chan struct{})}
	term := New(40, 10, func() {})
	defer term.Close()
	defer close(p.block)
	term.Attach(p)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			write(term, "\x1b[6n")
		}
		write(term, "still here")
	}()
	select {
	case <-done:
		expect(t, "screen", text(term, 10), "still here")
	case <-time.After(10 * time.Second):
		t.Fatal("the output waits for the input")
	}
}

func TestHistory(t *testing.T) {
	term, _ := newTerminal(t, 20, 3)
	write(term, "1\r\n2\r\n\x1b[31m3\x1b[m\r\n4\r\n5")
	expect(t, "screen", text(term, 3), "3|4|5")
	if _, cursor := term.View(3); cursor == nil || cursor.X != 1 || cursor.Y != 2 {
		t.Errorf("cursor: %+v", cursor)
	}
	term.Scroll(1)
	expect(t, "scrolled back", text(term, 3), "2|3|4")
	if _, cursor := term.View(3); cursor != nil {
		t.Errorf("a cursor in the history: %+v", cursor)
	}
	write(term, "\r\n6")
	expect(t, "the view stays there", text(term, 3), "2|3|4")
	term.Scroll(100)
	expect(t, "the beginning", text(term, 3), "1|2|3")
	if rows, _ := term.View(3); !strings.Contains(rows[2], "\x1b[31m3") {
		t.Errorf("the color is lost: %q", rows[2])
	}
	term.Scroll(-100)
	expect(t, "the end", text(term, 3), "4|5|6")

	term.Scroll(2)
	write(term, "\x1b[H\x1b[2J\x1b[3J")
	term.Scroll(5)
	expect(t, "cleared", text(term, 3), "")
	if n := term.Scrolled(); n != 0 {
		t.Errorf("scrolled back %d lines without a history", n)
	}
}

func TestHistoryLimit(t *testing.T) {
	term, _ := newTerminal(t, 20, 2)
	for i := range 3 * MaxHistory {
		write(term, fmt.Sprintf("%d\r\n", i))
	}
	term.Scroll(1 << 30)
	if n := term.Scrolled(); n < MaxHistory || n > 2*MaxHistory {
		t.Errorf("%d lines", n)
	}
	rows, _ := term.View(1)
	expect(t, "the oldest line", rows[0], fmt.Sprint(3*MaxHistory-1-term.Scrolled()))
}

// The line of the cursor stays on the screen when the terminal gets shorter
func TestResize(t *testing.T) {
	term, p := newTerminal(t, 20, 5)
	write(term, "1\r\n2\r\n3\r\n4\r\n$ ls")
	term.Resize(20, 2)
	expect(t, "shorter", text(term, 2), "4|$ ls")
	if _, cursor := term.View(2); cursor == nil || cursor.X != 4 || cursor.Y != 1 {
		t.Errorf("cursor: %+v", cursor)
	}
	term.Scroll(3)
	expect(t, "history", text(term, 2), "1|2")
	term.ScrollToEnd()
	term.Resize(20, 4)
	write(term, "\r\n5")
	expect(t, "taller", text(term, 4), "4|$ ls|5")
	term.SendKey(Key{Code: '.', Text: "."})
	p.waitInput(t, ".")
	if _, sizes := p.get(); !strings.HasSuffix(sizes, "20x4") {
		t.Errorf("the process got the sizes %q", sizes)
	}

	// nothing to scroll: the cursor is at the top
	term, _ = newTerminal(t, 20, 5)
	write(term, "1\r\n2")
	term.Resize(20, 3)
	expect(t, "rows below the cursor", text(term, 3), "1|2")
	term.Scroll(1)
	if term.Scrolled() != 0 {
		t.Error("a line was scrolled off")
	}
}

// A resize must not write into the middle of an escape sequence or a character
func TestResizeInSequence(t *testing.T) {
	for _, s := range []string{"\x1b[3|1mred", "\x1b|[31mred", "\x1b]0;ti|tle\x07red", "\xc5|\xb1red",
		"\x1b]0;title\x1b|\\red", "\x1bP$q|m\x1b\\red"} {
		a, b, _ := strings.Cut(s, "|")
		term, _ := newTerminal(t, 20, 4)
		write(term, "1\r\n2\r\n3\r\n"+a)
		term.Resize(20, 2)
		write(term, b)
		want := "3|red"
		if strings.Contains(s, "\xb1") {
			want = "3|űred"
		}
		expect(t, fmt.Sprintf("%q", s), text(term, 2), want)
	}
}

func TestSequence(t *testing.T) {
	for _, c := range []struct {
		chunks []string
		ground bool
	}{
		{[]string{"text"}, true},
		{[]string{"ű"}, true},
		{[]string{"a\xc5"}, false},
		{[]string{"a\xc5", "\xb1"}, true},
		{[]string{strings.Repeat("ű", 100) + "\xf0\x9f"}, false},
		{[]string{"\x1b"}, false},
		{[]string{"\x1b[1;3", "1"}, false},
		{[]string{"\x1b[1;3", "1m"}, true},
		{[]string{"\x1b]52;c;" + strings.Repeat("x", 100000)}, false},
		{[]string{"\x1b]52;c;" + strings.Repeat("x", 100000), "x", "\a"}, true},
		{[]string{"\x1b[31mred\x1b[m"}, true},
	} {
		var s sequence
		for _, chunk := range c.chunks {
			s.write([]byte(chunk))
		}
		if s.ground() != c.ground {
			t.Errorf("%.40q: ground %v", c.chunks, s.ground())
		}
	}
}

// After the end of the output the text is still there, without the emulator
func TestClose(t *testing.T) {
	var changes int
	term := New(20, 10, func() { changes++ })
	write(term, "1\r\n2\r\n3\r\n4")
	_ = term.Close()
	if !term.Closed() || changes != 2 {
		t.Errorf("closed %v, %d changes", term.Closed(), changes)
	}
	expect(t, "screen", text(term, 10), "1|2|3|4")
	expect(t, "the end in a smaller view", text(term, 2), "3|4")
	if _, cursor := term.View(10); cursor != nil {
		t.Errorf("a cursor after the end: %+v", cursor)
	}
	write(term, "more")
	term.SendKey(Key{Code: 'a', Text: "a"})
	term.Paste("a")
	term.Resize(5, 5)
	_ = term.Close()
	expect(t, "after the end", text(term, 10), "1|2|3|4")
}

// A panic of the emulator ends the terminal, not runtree
func TestEmulatorPanic(t *testing.T) {
	term := New(20, 10, func() {})
	term.em.RegisterCsiHandler('z', func(ansi.Params) bool { panic("a bug") })
	write(term, "before\x1b[z")
	write(term, "after")
	expect(t, "screen", text(term, 10), "The terminal emulator failed: a bug")
	if !term.Closed() {
		t.Error("the terminal is not closed")
	}
}

func TestText(t *testing.T) {
	term, _ := newTerminal(t, 20, 4)
	write(term, "\x1b[1mone\x1b[0m\r\n\r\n  two  \r\n3\r\n4\r\n5\r\n\r\n")
	want := "one\n\n  two\n3\n4\n5\n"
	if got, complete := term.Text(); got != want || !complete {
		t.Errorf("%q, complete: %v", got, complete)
	}
	_ = term.Close()
	if got, _ := term.Text(); got != want {
		t.Errorf("after the end: %q", got)
	}

	term, _ = newTerminal(t, 20, 4)
	write(term, strings.Repeat("x\r\n", 2*MaxHistory))
	if got, complete := term.Text(); complete || strings.Count(got, "\n") < MaxHistory {
		t.Errorf("%d lines, complete: %v", strings.Count(got, "\n"), complete)
	}
}
