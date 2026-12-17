// Package vterm is the terminal emulator of runtree-tui: it keeps the screen and the history of the terminal of a
// process, and encodes the keys for it. It wraps charm.land/cvt, works around its gaps, and keeps the history as text
// (the cells of cvt need ten times more memory).
package vterm

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"unicode"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

// MaxHistory is the number of lines that a terminal keeps after they scrolled off its screen
const MaxHistory = 10000

// Key is a key press
type Key = cvt.KeyPressEvent

// Process is the process in the terminal. Its methods may block, they are called from a goroutine of the terminal.
type Process interface {
	Type(input []byte) error // the input: the keys, and the replies of the terminal
	Resize(w, h int) error
}

// Cursor is the cursor on the screen of the terminal
type Cursor struct {
	X, Y  int
	Shape int // 0: block, 1: underline, 2: bar
	Blink bool
}

// Terminal is the terminal of a process. The output of the process is written to it, it is closed at the end of the
// output; then the process gets no more input, but the screen and the history can still be shown. Its methods can be
// called from any goroutine.
type Terminal struct {
	onChange func()

	lock     sync.Mutex
	em       *cvt.Emulator // nil after Close
	w, h     int           // the size that was asked for, the emulator gets it when seq is at its ground state
	seq      sequence
	mouse    mouseModes
	history  []string // the lines that scrolled off the screen, rendered
	dropped  bool     // the oldest lines of the history
	scroll   int      // how many lines the view is scrolled back
	lastRows []string // the screen after Close

	input *inputQueue
}

// New returns a terminal of w columns and h rows. onChange is called after its content changed, from the goroutine that
// writes the output; it must not call the terminal.
func New(w, h int, onChange func()) *Terminal {
	t := &Terminal{onChange: onChange, em: cvt.NewEmulator(max(w, 1), max(h, 1)), w: max(w, 1), h: max(h, 1),
		input: newInputQueue()}
	t.em.Scrollback().SetSink(t.scrolledOff)
	t.em.RegisterCsiHandler('J', func(params ansi.Params) bool {
		if n, _, _ := params.Param(0, 0); n == 3 { // e.g. clear(1)
			t.history, t.scroll, t.dropped = nil, 0, false
		}
		return false // cvt clears the screen
	})
	t.em.SetCallbacks(cvt.Callbacks{
		EnableMode:  func(mode ansi.Mode) { t.mouse.set(mode, true) },
		DisableMode: func(mode ansi.Mode) { t.mouse.set(mode, false) },
	})
	t.em.RegisterEscHandler('c', func() bool { // a full reset, e.g. reset(1)
		t.mouse = mouseModes{}
		return false // cvt does the rest
	})
	go t.input.readFrom(t.em)
	return t
}

// Attach connects the process: it gets the input from now on, also the one that was typed before. It must be called at
// most once.
func (t *Terminal) Attach(p Process) {
	go t.input.sendTo(p)
}

// scrolledOff gets the lines that scroll off the screen, while the output is written
func (t *Terminal) scrolledOff(line uv.Line) {
	// the history is cut in larger steps, so that a line does not move all the others
	const step = MaxHistory / 10
	if len(t.history) >= MaxHistory+step {
		t.history = append(make([]string, 0, MaxHistory+step), t.history[step:]...)
		t.dropped = true
	}
	t.history = append(t.history, line.Render())
	if t.scroll > 0 { // the view stays where it is
		t.scroll = min(t.scroll+1, len(t.history))
	}
}

// Write gets the output of the process. It never fails.
func (t *Terminal) Write(p []byte) (int, error) {
	t.lock.Lock()
	t.write(p)
	t.lock.Unlock()
	t.onChange()
	return len(p), nil
}

func (t *Terminal) write(p []byte) {
	if t.em == nil {
		return
	}
	// The output comes from any program. A bug of the emulator must not stop runtree, that runs the other nodes.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("the terminal emulator failed, it does not show the rest of the output", "error", r)
			t.lastRows = []string{fmt.Sprintf("The terminal emulator failed: %v", r)}
			t.closeEmulator()
		}
	}()
	_, _ = t.em.Write(p)
	t.seq.write(p)
	t.applySize()
}

// Close is called at the end of the output. It frees the emulator, only the text of the terminal is kept.
func (t *Terminal) Close() error {
	t.lock.Lock()
	if t.em != nil {
		t.lastRows = t.rows()
		for len(t.lastRows) > 0 && strings.TrimSpace(t.lastRows[len(t.lastRows)-1]) == "" {
			t.lastRows = t.lastRows[:len(t.lastRows)-1]
		}
		t.closeEmulator()
	}
	t.lock.Unlock()
	t.onChange()
	return nil
}

func (t *Terminal) closeEmulator() {
	_ = t.em.Close() // ends the goroutines of the input
	t.em = nil
}

// Closed tells that the output ended
func (t *Terminal) Closed() bool {
	t.lock.Lock()
	defer t.lock.Unlock()
	return t.em == nil
}

// Resize changes the size of the terminal, and of the process
func (t *Terminal) Resize(w, h int) {
	t.lock.Lock()
	defer t.lock.Unlock()
	w, h = max(w, 1), max(h, 1)
	if t.em == nil || t.w == w && t.h == h {
		return
	}
	t.w, t.h = w, h
	t.applySize()
	t.input.resize(w, h)
}

// applySize gives the size to the emulator, when it is not in the middle of an escape sequence. cvt cuts off the bottom
// rows when the terminal gets shorter, with the line of the cursor too: the top rows are scrolled into the history
// first, so that the line of the cursor stays on the screen.
func (t *Terminal) applySize() {
	if t.em.Width() == t.w && t.em.Height() == t.h || !t.seq.ground() {
		return
	}
	if p := t.em.CursorPosition(); !t.em.IsAltScreen() && p.Y >= t.h {
		up := p.Y - t.h + 1
		_, _ = fmt.Fprintf(t.em, "\x1b[r\x1b[%d;1H%s\x1b[%d;%dH", t.em.Height(), strings.Repeat("\n", up),
			p.Y-up+1, p.X+1)
	}
	t.em.Resize(t.w, t.h)
}

// SendKey sends a key to the process, as a terminal does
func (t *Terminal) SendKey(k Key) {
	k, ok := cleanKey(k)
	if !ok {
		return
	}
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.em != nil {
		t.em.SendKey(k)
	}
}

// cleanKey works around cvt 1.0.1. It sends a NUL or an invalid character for the keys that send nothing in a terminal
// (Windows reports the modifier keys too), and nothing for Enter, the arrows or Ctrl+C while a lock (e.g. CapsLock) is
// on.
func cleanKey(k Key) (Key, bool) {
	if k.Text == "\x00" {
		k.Text = ""
	}
	k.Mod &^= uv.ModCapsLock | uv.ModNumLock | uv.ModScrollLock
	none := k.Code == 0 || k.Code >= cvt.KeyCapsLock && k.Code <= cvt.KeyIsoLevel5Shift
	return k, k.Text != "" || !none
}

// Paste sends a text to the process, as a terminal pastes it: the line breaks are Enter keys, and the other control
// characters are dropped (an escape sequence in the text could end a bracketed paste, so that the rest would be typed).
func (t *Terminal) Paste(text string) {
	text = CleanPaste(text)
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.em != nil {
		t.em.Paste(text)
	}
}

// CleanPaste returns the input of a pasted text, see Paste: its line breaks are CRs. On Windows the input library puts a
// NUL before the characters that need Shift, Ctrl or AltGr (see cleanKey), and it gives both CR and LF as LF. LF is a key
// with Ctrl there, so it has a NUL, and CR has not: this way CR LF is one line break, and an empty line is kept.
func CleanPaste(text string) string {
	if strings.Contains(text, "\x00") {
		text = strings.NewReplacer("\x00\n", "\n", "\n", "\r").Replace(text)
	}
	text = strings.Map(func(r rune) rune {
		if r != '\t' && r != '\r' && r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	return strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(text)
}

// Scroll scrolls the view back (to the older lines) by a number of lines, or forward when it is negative
func (t *Terminal) Scroll(lines int) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.scroll = max(min(t.scroll+lines, len(t.history)), 0)
}

// ScrollToEnd shows the screen again
func (t *Terminal) ScrollToEnd() {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.scroll = 0
}

// Scrolled is how many lines the view is scrolled back
func (t *Terminal) Scrolled() int {
	t.lock.Lock()
	defer t.lock.Unlock()
	return t.scroll
}

// View returns at most h rows of the terminal, with their styles as escape sequences: the screen, or the lines where
// the view is scrolled back to. A row may be longer than the width of the terminal, when it was narrowed. The cursor is
// nil when it is not shown.
func (t *Terminal) View(h int) ([]string, *Cursor) {
	t.lock.Lock()
	defer t.lock.Unlock()
	rows := t.lastRows
	if t.em != nil {
		rows = t.rows()
	} else if t.scroll == 0 && len(rows) > h { // the last rows matter after the end
		rows = rows[len(rows)-h:]
	}
	if t.scroll > 0 {
		back := t.history[len(t.history)-t.scroll:]
		back = back[:min(len(back), h)]
		rows = append(append(make([]string, 0, h), back...), rows[:min(len(rows), h-len(back))]...)
	}
	rows = rows[:min(len(rows), h)]
	if t.em == nil || t.scroll > 0 || t.em.CursorHidden() {
		return rows, nil
	}
	p := t.em.CursorPosition()
	if p.Y >= h {
		return rows, nil
	}
	style, blink := t.em.CursorStyle()
	return rows, &Cursor{X: p.X, Y: p.Y, Shape: int(style), Blink: blink}
}

// Text returns the history and the screen without styles, every line with a line break. It is not complete when the
// oldest lines were dropped, see MaxHistory.
func (t *Terminal) Text() (text string, complete bool) {
	t.lock.Lock()
	defer t.lock.Unlock()
	rows := t.lastRows
	if t.em != nil {
		rows = t.rows()
	}
	var b strings.Builder
	empty := 0 // the empty lines at the end are left out
	for _, part := range [][]string{t.history, rows} {
		for _, row := range part {
			row = strings.TrimRight(ansi.Strip(row), " ")
			if row == "" {
				empty++
				continue
			}
			b.WriteString(strings.Repeat("\n", empty) + row + "\n")
			empty = 0
		}
	}
	return b.String(), !t.dropped
}

// rows renders the screen of the emulator
func (t *Terminal) rows() []string {
	return strings.Split(t.em.Render(), "\n")
}

// sequence follows the escape sequences and the UTF-8 characters of the output, to know whether a chunk of it ended in
// the middle of one. Only the end of the chunks is parsed: an ESC always starts a new sequence.
type sequence struct {
	parser *ansi.Parser
}

func (s *sequence) write(p []byte) {
	if s.parser == nil {
		s.parser = ansi.NewParser()
		s.parser.SetDataSize(1) // only its state is used
	}
	const maxRune = 4
	start := 0
	if i := bytes.LastIndexByte(p, ansi.ESC); i >= 0 {
		start = i
		s.parser.Reset()
	} else if s.parser.State() == parser.GroundState {
		start = max(len(p)-maxRune, 0)
		for start < len(p) && p[start]&0xC0 == 0x80 { // the rest of a character
			start++
		}
	}
	for _, b := range p[start:] {
		s.parser.Advance(b)
	}
}

func (s *sequence) ground() bool {
	return s.parser == nil || s.parser.State() == parser.GroundState
}
