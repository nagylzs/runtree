//go:build !windows

package tui

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/nagylzs/runtree/internal/config"
)

const asTUIEnv = "RUNTREE_TEST_TUI"

// TestMain runs runtree-tui instead of the tests in the processes that TestTerminalClosed starts
func TestMain(m *testing.M) {
	if file := os.Getenv(asTUIEnv); file != "" {
		args := config.TUICLIArgs{FocusKey: "ctrl+g"}
		args.MaxDepth = config.DefaultMaxDepth
		os.Exit(Run(args, file))
	}
	os.Exit(m.Run())
}

func TestWatchTerminal(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tty.Close() }()
	closed := make(chan struct{})
	stop := watchTerminal(tty.Fd(), 10*time.Millisecond, func() { close(closed) })
	defer stop()
	_, _ = ptmx.Write([]byte("input that nobody reads\n"))
	select {
	case <-closed:
		t.Fatal("the terminal is not closed yet")
	case <-time.After(200 * time.Millisecond):
	}
	_ = ptmx.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("it was not noticed that the terminal is closed")
	}
}

// The terminal is closed while a shell that started runtree-tui traps SIGHUP, or ignores it: runtree-tui does not get the
// signal, but it quits like when it gets it. A paused node does not keep it there.
func TestTerminalClosed(t *testing.T) {
	for _, trap := range []string{"trap : HUP", "trap '' HUP"} {
		dir := t.TempDir()
		tree, code, started := filepath.Join(dir, "tree.yaml"), filepath.Join(dir, "code"), filepath.Join(dir, "started")
		if err := os.WriteFile(tree, []byte(`
tree:
  par:
    - {args: ["false"], on_error: paused}
    - [sh, -c, "echo > '`+started+`'; exec sleep 60"]
`), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", "-c", trap+`; "$0"; echo $? > "$1.tmp"; mv "$1.tmp" "$1"`, os.Args[0], code)
		cmd.Env = append(os.Environ(), asTUIEnv+"="+tree, "TERM=xterm-256color")
		ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
		if err != nil {
			t.Fatal(err)
		}
		// if the test fails: the shell and runtree-tui are one process group, the process of the node exits with its terminal
		t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		go func() { _, _ = io.Copy(io.Discard, ptmx) }()
		waitFile(t, started)
		_ = ptmx.Close()
		if got := strings.TrimSpace(waitFile(t, code)); got != "129" {
			t.Errorf("%s: the exit code is %s, want 129", trap, got)
		}
		_ = cmd.Wait()
	}
}

// waitFile returns the content of a file when it exists
func waitFile(t *testing.T, path string) string {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil {
			return string(b)
		}
	}
	t.Fatalf("no %s", filepath.Base(path))
	return ""
}
