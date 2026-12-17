package vterm

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestMouse(t *testing.T) {
	at := uv.Mouse{X: 2, Y: 4, Button: uv.MouseLeft}
	far := uv.Mouse{X: 150, Y: 4, Button: uv.MouseRight}
	wheel := uv.Mouse{X: 2, Y: 4, Button: uv.MouseWheelDown}
	all := []Mouse{MouseClick(at), MouseMotion(at), MouseRelease(at), MouseWheel(wheel), MouseClick(far)}
	for _, c := range []struct {
		name, output string
		uses         bool
		want         string
	}{
		{"no mouse", "", false, ""},
		{"turned off", "\x1b[?1002h\x1b[?1006h\x1b[?1002l", false, ""},
		{"reset", "\x1b[?1002h\x1bc", false, ""},
		{"presses", "\x1b[?9h", true, "\x1b[M #%\x1b[M\"\xb7%"},
		{"old encoding", "\x1b[?1000h", true, "\x1b[M #%\x1b[M##%\x1b[Ma#%\x1b[M\"\xb7%"},
		{"clicks", "\x1b[?1000;1006h", true, "\x1b[<0;3;5M\x1b[<0;3;5m\x1b[<65;3;5M\x1b[<2;151;5M"},
		{"drag", "\x1b[?1002h\x1b[?1006h", true,
			"\x1b[<0;3;5M\x1b[<32;3;5M\x1b[<0;3;5m\x1b[<65;3;5M\x1b[<2;151;5M"},
	} {
		term, p := newTerminal(t, 200, 24)
		write(term, c.output)
		for _, e := range all {
			if got := term.SendMouse(e); got != c.uses {
				t.Errorf("%s: SendMouse(%T) is %v", c.name, e, got)
			}
		}
		p.waitInput(t, c.want)
		_ = term.Close()
		if term.SendMouse(all[0]) {
			t.Errorf("%s: a closed terminal uses the mouse", c.name)
		}
	}
}

// The wheel is arrow keys in a full screen program that does not use the mouse. In the history the process gets nothing.
func TestWheel(t *testing.T) {
	term, p := newTerminal(t, 20, 5)
	up, down := MouseWheel(uv.Mouse{Button: uv.MouseWheelUp}), MouseWheel(uv.Mouse{Button: uv.MouseWheelDown})
	write(term, strings.Repeat("line\r\n", 20))
	if term.SendMouse(up) {
		t.Error("the shell got the wheel")
	}
	write(term, "\x1b[?1049h")
	if !term.SendMouse(up) || !term.SendMouse(down) || term.SendMouse(MouseClick(uv.Mouse{Button: uv.MouseLeft})) {
		t.Error("in the alternate screen")
	}
	p.waitInput(t, "\x1b[A\x1b[A\x1b[A\x1b[B\x1b[B\x1b[B")

	write(term, "\x1b[?1049l\x1b[?1000h")
	term.Scroll(3)
	if term.SendMouse(up) {
		t.Error("the process got the wheel while the view is scrolled back")
	}
}
