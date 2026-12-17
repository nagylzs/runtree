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

// messageRoom is the width of the status line that a file name in a message leaves free for the rest
const messageRoom = 65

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
		name := unquote(strings.TrimSpace(d.name))
		if name == "" {
			return d, nil
		}
		m.show("Saving, waiting for the end of the output")
		shown := shortPath(name, max(m.w-messageRoom, 30))
		return nil, func() tea.Msg { // not in the main loop: the disk may be slow
			message, saved := saveTerminal(d.term, name, shown)
			m.show(message)
			if saved {
				return nil
			}
			return notSavedMsg{d}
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
	input := shortPath(d.name+"█", w-2) // the end is what is edited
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

// unquote drops the quotes around a path, e.g. of "Copy as path" in the Explorer of Windows
func unquote(name string) string {
	if len(name) >= 2 && name[0] == '"' && name[len(name)-1] == '"' {
		return name[1 : len(name)-1]
	}
	return name
}

// validName tells if a path can be the name of a file. On Windows the devices (e.g. nul, \\.\x) and the alternate data
// streams (file:stream) can be opened like files, but the text would be lost there.
func validName(path string) bool {
	volume := filepath.VolumeName(path)
	if strings.HasPrefix(filepath.ToSlash(volume), "//./") {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(path[len(volume):]), "/") {
		if part != "" && part != ".." && !filepath.IsLocal(part) {
			return false
		}
	}
	return true
}

// shortPath cuts the beginning of a path that is wider than w: its end tells more
func shortPath(path string, w int) string {
	path = oneLine(path)
	if over := ansi.StringWidth(path) - w; over > 0 {
		return "…" + ansi.TruncateLeft(path, over+1, "")
	}
	return path
}

// saveTerminal writes the text of a terminal into a new file, and returns the message about it, and whether it
// succeeded. shown is the name of the file in the message.
func saveTerminal(term *vterm.Terminal, name, shown string) (message string, saved bool) {
	// the runner may still be sending the end of the output
	for end := time.Now().Add(outputEnd); !term.Closed() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if rest, ok := strings.CutPrefix(name, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		if home, err := os.UserHomeDir(); err == nil {
			name = home + rest
		}
	}
	if !validName(name) {
		return "Not saved, this cannot be the name of a file: " + shown, false
	}
	text, complete := term.Text()
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if errors.Is(err, fs.ErrExist) {
		return "Not saved, the file exists already: " + shown, false
	}
	if err != nil {
		return fmt.Sprintf("Not saved, %s: %s", reason(err), shown), false
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Sprintf("Not saved completely, %s: %s", reason(err), shown), false
	}
	lines := strings.Count(text, "\n")
	if !complete {
		return fmt.Sprintf("Saved the last %d lines (the older ones are not kept): %s", lines, shown), true
	}
	return fmt.Sprintf("Saved %d line(s): %s", lines, shown), true
}

// reason returns an error of a file without its path, that may be long
func reason(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return err.Error()
}
