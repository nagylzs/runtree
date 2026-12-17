package vterm

import (
	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The mouse events: their position is the cell on the screen of the terminal, from 0
type (
	Mouse        = cvt.Mouse
	MouseClick   = cvt.MouseClick
	MouseRelease = cvt.MouseRelease
	MouseMotion  = cvt.MouseMotion
	MouseWheel   = cvt.MouseWheel
)

const wheelLines = 3 // the arrow keys for a step of the wheel

// mouseModes are the modes in which the process gets the mouse
type mouseModes struct {
	modes map[ansi.Mode]bool
}

func (m *mouseModes) set(mode ansi.Mode, on bool) {
	switch mode {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent, ansi.ModeMouseExtSgr:
		if m.modes == nil {
			m.modes = make(map[ansi.Mode]bool)
		}
		m.modes[mode] = on
	}
}

// encode returns the input for a mouse event ("" when the process does not want this event), and tells if the process
// uses the mouse. (cvt 1.0.1 sends the events too that the process did not ask for, and its old encoding is wrong for
// the releases and after the column 94.)
func (m *mouseModes) encode(e Mouse) (string, bool) {
	drag := m.modes[ansi.ModeMouseButtonEvent] || m.modes[ansi.ModeMouseAnyEvent]
	release := drag || m.modes[ansi.ModeMouseNormal]
	if !release && !m.modes[ansi.ModeMouseX10] {
		return "", false
	}
	_, isMotion := e.(MouseMotion)
	_, isRelease := e.(MouseRelease)
	_, isWheel := e.(MouseWheel)
	if isMotion && !drag || (isRelease || isWheel) && !release {
		return "", true
	}
	mouse := e.Mouse()
	sgr := m.modes[ansi.ModeMouseExtSgr]
	if isRelease && !sgr {
		mouse.Button = uv.MouseNone // the old encoding does not tell which one
	}
	b := ansi.EncodeMouseButton(mouse.Button, isMotion, mouse.Mod.Contains(uv.ModShift), mouse.Mod.Contains(uv.ModAlt),
		mouse.Mod.Contains(uv.ModCtrl))
	if sgr {
		return ansi.MouseSgr(b, mouse.X, mouse.Y, isRelease), true
	}
	const offset, most = 32, 222 // a coordinate is one byte
	if mouse.X > most || mouse.Y > most || b > 255-offset {
		return "", true
	}
	return "\x1b[M" + string([]byte{b + offset, byte(mouse.X + offset + 1), byte(mouse.Y + offset + 1)}), true
}

// SendMouse sends a mouse event to the process, and tells if the process uses the mouse. The wheel sends arrow keys to a
// full screen program that does not use the mouse (e.g. less), as other terminals do. When the view is scrolled back,
// the process gets nothing: it does not know what is there.
func (t *Terminal) SendMouse(e Mouse) bool {
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.em == nil || t.scroll > 0 {
		return false
	}
	if input, ok := t.mouse.encode(e); ok {
		if input != "" {
			t.input.add([]byte(input))
		}
		return true
	}
	wheel, ok := e.(MouseWheel)
	if !ok || !t.em.IsAltScreen() {
		return false
	}
	keys := map[uv.MouseButton]rune{uv.MouseWheelUp: uv.KeyUp, uv.MouseWheelDown: uv.KeyDown}
	if code, ok := keys[wheel.Button]; ok {
		for range wheelLines {
			t.em.SendKey(Key{Code: code})
		}
	}
	return true
}
