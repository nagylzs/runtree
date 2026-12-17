package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
		cmd()
		if got := m.currentMessage(); !strings.HasPrefix(got, want) {
			t.Errorf("message: %q, want %q", got, want)
		}
	}
	run(press(t, m, "enter"), "Saved 32 line(s): "+file)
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
	run(save(filepath.Join(file, "x")), "Not saved: ")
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
	saveTerminal(term, file)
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
