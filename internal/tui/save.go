package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/vterm"
)

// outputEnd is how long saving waits for the rest of the output after the process has exited
const outputEnd = 5 * time.Second

// saveDialog asks for the name of the file where the text of a terminal is saved
type saveDialog struct {
	term *vterm.Terminal
	name string
}

// newSaveDialog offers a file in the current directory, named after the node and the time
func newSaveDialog(term *vterm.Terminal, label string, now time.Time) *saveDialog {
	return &saveDialog{term: term, name: fileName(label) + "-" + now.Format("20060102-150405") + ".log"}
}

// fileName makes a file name of a label, that is valid on Windows too
func fileName(label string) string {
	const maxRunes = 60
	words := strings.FieldsFunc(label, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '_' && r != '-' && r != '.'
	})
	name := []rune(strings.Join(words, "-"))
	if s := strings.Trim(string(name[:min(len(name), maxRunes)]), "-."); s != "" {
		return s
	}
	return "terminal"
}

func (d *saveDialog) key(m *model, k string) (dialog, tea.Cmd) {
	switch k {
	case "esc", "ctrl+c":
		return nil, nil
	case "enter":
		name := strings.TrimSpace(d.name)
		if name == "" {
			return d, nil
		}
		return nil, func() tea.Msg { // not in the main loop: the disk may be slow
			m.show(saveTerminal(d.term, name))
			return nil
		}
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(d.name)
		d.name = d.name[:len(d.name)-size]
	case "ctrl+u":
		d.name = ""
	case "space":
		d.name += " "
	default:
		if utf8.RuneCountInString(k) == 1 {
			d.name += k
		}
	}
	return d, nil
}

func (d *saveDialog) paste(text string) {
	line, _, _ := strings.Cut(text, "\r")
	d.name += oneLine(line)
}

func (d *saveDialog) view(_ *model, w, h int) []string {
	input := d.name + "█"
	if over := ansi.StringWidth(input) - (w - 2); over > 0 { // the end is what is edited
		input = "…" + ansi.TruncateLeft(input, over+1, "")
	}
	rows := []string{styleTitle.Render("Save the terminal"), "", "File name:", "> " + input, ""}
	if dir, err := os.Getwd(); err == nil {
		rows = append(rows, wrap("A relative name is in "+dir, w)...)
	}
	end := "Enter save   Ctrl+U clear   Esc cancel"
	if len(rows)+2 > h {
		return []string{rows[0], rows[3], end}
	}
	return append(rows, "", end)
}

// saveTerminal writes the text of a terminal into a new file, and returns the message about it
func saveTerminal(term *vterm.Terminal, name string) string {
	// the runner may still be sending the end of the output
	for end := time.Now().Add(outputEnd); !term.Closed() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if rest, ok := strings.CutPrefix(name, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		if home, err := os.UserHomeDir(); err == nil {
			name = home + rest
		}
	}
	if abs, err := filepath.Abs(name); err == nil {
		name = abs
	}
	text, complete := term.Text()
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if errors.Is(err, fs.ErrExist) {
		return "Not saved, the file exists already: " + name
	}
	if err != nil {
		return "Not saved: " + err.Error()
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return "Not saved completely: " + err.Error()
	}
	lines := strings.Count(text, "\n")
	if !complete {
		return fmt.Sprintf("Saved the last %d lines (the older ones are not kept): %s", lines, name)
	}
	return fmt.Sprintf("Saved %d line(s): %s", lines, name)
}
