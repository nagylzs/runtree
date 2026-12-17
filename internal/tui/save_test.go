package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/vterm"
)

// s saves the terminal of a process that has exited, and goes to the process while it runs
func TestSaveTerminal(t *testing.T) {
	m := newTestModel(t, testTree, 100, 14)
	typed := &typedInput{}
	term := addTerminal(m, node(t, m, "db"), "\x1b[31mred\x1b[0m line\r\n"+strings.Repeat("line\r\n", 30)+"árvíz  \r\n")
	term.Attach(typed)
	press(t, m, "down", "enter", "s")
	typed.wait(t, "s")
	if m.dialog != nil {
		t.Fatal("s was a command while the process runs")
	}
	if strings.Contains(screen(t, m)[13], "Save") {
		t.Error("it can be saved while the process runs")
	}
	_ = term.Close()
	if last := screen(t, m)[13]; !strings.Contains(last, "EXITED  Esc Tree  s Save  Esc z Full screen") {
		t.Errorf("status line: %q", last)
	}

	press(t, m, "s")
	d, ok := m.dialog.(*saveDialog)
	if !ok {
		t.Fatalf("dialog: %T", m.dialog)
	}
	if !strings.HasPrefix(d.name, "Database-2") || !strings.HasSuffix(d.name, ".log") {
		t.Errorf("name: %q", d.name)
	}
	file := filepath.Join(t.TempDir(), "my é.log")
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m.Update(tea.PasteMsg{Content: strings.TrimSuffix(file, "é.log")})
	press(t, m, "é", ".", "l", "o", "g", "g", "backspace")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "é.log█") {
		t.Errorf("the end of the name is not shown:\n%s", got)
	}
	run := func(cmd tea.Cmd, want string) {
		t.Helper()
		if cmd == nil {
			t.Fatal("nothing is saved")
		}
		if got := m.currentMessage(); !strings.HasPrefix(got, "Saving") {
			t.Errorf("message before the end: %q", got)
		}
		m.Update(cmd())
		if got := m.currentMessage(); !strings.HasPrefix(got, want) {
			t.Errorf("message: %q, want %q", got, want)
		}
	}
	run(press(t, m, "enter"), "Saved 32 line(s): ")
	if m.dialog != nil || !m.inTerm {
		t.Error("it did not go back to the terminal")
	}
	want := "red line\n" + strings.Repeat("line\n", 30) + "árvíz\n"
	if got, err := os.ReadFile(file); err != nil || string(got) != want {
		t.Errorf("%v, the file: %q", err, got)
	}

	// an existing file is kept
	save := func(name string) tea.Cmd {
		press(t, m, "s")
		m.dialog.(*saveDialog).name = name
		return press(t, m, "enter")
	}
	_ = os.WriteFile(file, []byte("mine"), 0o600)
	run(save(file), "Not saved, the file exists already")
	if got, _ := os.ReadFile(file); string(got) != "mine" {
		t.Errorf("it was overwritten: %q", got)
	}
	run(save(filepath.Join(file, "x")), "Not saved, ")
	if got := m.currentMessage(); !strings.HasSuffix(got, "é.log"+string(filepath.Separator)+"x") {
		t.Errorf("the end of the path is not in the message: %q", got)
	}
	press(t, m, "s")
	if got := m.dialog.(*saveDialog).name; got != filepath.Join(file, "x") {
		t.Errorf("the name that failed is not offered again, but %q", got)
	}
	press(t, m, "esc", "s")
	if got := m.dialog.(*saveDialog).name; !strings.HasPrefix(got, "Database-2") {
		t.Errorf("offered after that: %q", got)
	}
	press(t, m, "esc")
	quoted := filepath.Join(filepath.Dir(file), "quoted.log")
	run(save(`"`+quoted+`"`), "Saved 32")
	if _, err := os.Stat(quoted); err != nil {
		t.Error(err)
	}
	if cmd := save(" "); cmd != nil || m.dialog == nil {
		t.Error("a file without a name")
	}
	press(t, m, "esc")
	if m.dialog != nil || !m.inTerm {
		t.Error("Esc did not close only the question")
	}
}

// The end of the output comes after the exit status
func TestSaveWaitsForTheOutput(t *testing.T) {
	m := newTestModel(t, testTree, 100, 14)
	term := addTerminal(m, node(t, m, "db"), "first\r\n")
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = term.Write([]byte("last\r\n"))
		_ = term.Close()
	}()
	file := filepath.Join(t.TempDir(), "a.log")
	if message, saved := saveTerminal(term, file, 200); !saved {
		t.Error(message)
	}
	if got, _ := os.ReadFile(file); string(got) != "first\nlast\n" {
		t.Errorf("the file: %q", got)
	}
}

func TestSaveDialogSize(t *testing.T) {
	for h := 6; h < 20; h++ {
		for _, w := range []int{30, 60, 100} {
			m := newTestModel(t, testTree, w, h)
			addTerminal(m, node(t, m, "db"), "x")
			_ = m.terms.get(node(t, m, "db")).Close()
			press(t, m, "down", "enter", "s")
			if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, ".log█") || !strings.Contains(got, "Enter save") {
				t.Errorf("%dx%d:\n%s", w, h, got)
			}
		}
	}
}

// Windows opens these like files, but the text would be lost
func TestValidName(t *testing.T) {
	for _, name := range []string{"a.log", "a b.log", "../a.log", "../../x/./a.log", "~/a.log", filepath.Join(t.TempDir(), "a.log"),
		"console.log", "null"} {
		if !validName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	for _, name := range []string{`C:\a\b.log`, `C:b.log`, `\\server\share\a.log`} {
		if !validName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	for _, name := range []string{"con", "CON", "nul", "NUL ", "com1", "stream:x.log", `C:\x\nul`, `C:\a.log:b`, `\\.\nul`, `//./con`, `a\con`} {
		if validName(name) {
			t.Errorf("%q is accepted", name)
		}
	}
}

// The messages keep the reason and the end of the path, next to the counts
func TestSaveMessageFits(t *testing.T) {
	for _, w := range []int{80, 110} {
		m := newTestModel(t, testTree, w, 14)
		m.tree.Lock("test")
		node(t, m, "gate").Status, node(t, m, "web").Status = rt.StatusFailed, rt.StatusPaused
		m.tree.UnLock()
		_ = addTerminal(m, node(t, m, "db"), "text\r\n").Close()
		press(t, m, "down", "enter")
		dir := filepath.Join(t.TempDir(), strings.Repeat("long", 25))
		for _, c := range []struct{ name, want string }{
			{filepath.Join(dir, "missing.log"), "Not saved, "},
			{filepath.Join(filepath.Dir(dir), strings.Repeat("long", 25)+"missing.log"), "Saved 1 line(s): …"},
			{filepath.Join(filepath.Dir(dir), strings.Repeat("long", 25)+"missing.log"), "Not saved, the file exists already: …"},
		} {
			press(t, m, "s")
			m.dialog.(*saveDialog).name = c.name
			m.Update(press(t, m, "enter")())
			last := screen(t, m)[13]
			if !strings.HasPrefix(last, c.want) || !strings.Contains(last, "ssing.log") || !strings.Contains(last, "1 failed") {
				t.Errorf("%d columns: %q, want %q", w, last, c.want)
			}
			press(t, m, "s", "esc")
		}
	}
	term := vterm.New(20, 4, func() {})
	_ = term.Close()
	if got, _ := saveTerminal(term, filepath.Join(t.TempDir(), "no", "a.log"), 30); ansi.StringWidth(got) > 40+11 || strings.Contains(got, ":") {
		t.Errorf("without room for the path: %q", got)
	}
}

func TestShortPath(t *testing.T) {
	for _, c := range []struct {
		path string
		w    int
		want string
	}{{"a.log", 5, "a.log"}, {"/long/path/a.log", 8, "…h/a.log"}} {
		if got := shortPath(c.path, c.w); got != c.want {
			t.Errorf("%s in %d columns: %q, want %q", c.path, c.w, got, c.want)
		}
	}
}

func TestFileName(t *testing.T) {
	for label, want := range map[string]string{
		"file 1": "file-1", "../../etc/passwd": "etc-passwd", `C:\x: "y" <z>?`: "C-x-y-z", "Árvíz (2)": "Árvíz-2",
		"": "terminal", "***": "terminal", "v1.2_b": "v1.2_b", strings.Repeat("é", 100): strings.Repeat("é", 60),
	} {
		if got := fileName(label); got != want {
			t.Errorf("%q: %q, want %q", label, got, want)
		}
	}
}
