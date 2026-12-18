package headless

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nagylzs/runtree/internal/app"
	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/lockfile"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
)

func writeTree(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tree.rt.yaml")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadTree(t *testing.T, source string) *rt.Tree {
	t.Helper()
	tree, _, _, err := app.LoadTree(writeTree(t, source), config.RunArgs{MaxDepth: config.DefaultMaxDepth})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// startRunner starts a TCP runner for the test, and returns its address. The tests do not use the local runner:
// a run stops it when it ends, then it cannot start processes anymore.
func startRunner(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = runner.RunNewServer(context.Background(), conn, slog.New(slog.DiscardHandler)) }()
		}
	}()
	return l.Addr().String()
}

// skipOnWindows skips a test that runs Unix commands (sh, sleep, true): windows_test.go has tests for Windows
func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("on Windows: " + why)
	}
}

type result struct {
	code           int
	stdout, stderr string
}

// run runs the tree with runtree-headless, opts can change the options
func run(t *testing.T, source string, sigs chan os.Signal, opts ...func(*config.HeadlessCLIArgs)) result {
	t.Helper()
	args := config.HeadlessCLIArgs{RunArgs: config.RunArgs{MaxDepth: config.DefaultMaxDepth, Runner: startRunner(t),
		NoSSHShare: true}}
	for _, o := range opts {
		o(&args)
	}
	if sigs == nil {
		sigs = make(chan os.Signal)
	}
	stdout, stderr := &syncBuffer{}, &syncBuffer{}
	done := make(chan int, 1)
	go func() { done <- Run(args, writeTree(t, source), stdout, stderr, sigs) }()
	select {
	case code := <-done:
		return result{code, stdout.String(), stderr.String()}
	case <-time.After(30 * time.Second):
		t.Fatalf("the run did not end, stderr:\n%s", stderr.String())
	}
	return result{}
}

func (r result) check(t *testing.T, code int, stdout []string, stderr []string) {
	t.Helper()
	if r.code != code {
		t.Errorf("the exit code is %d, want %d", r.code, code)
	}
	for _, s := range stdout {
		if !strings.Contains(r.stdout, s) {
			t.Errorf("%q is not in the output:\n%s", s, r.stdout)
		}
	}
	for _, s := range stderr {
		if !strings.Contains(r.stderr, s) {
			t.Errorf("%q is not in stderr:\n%s", s, r.stderr)
		}
	}
}

func TestRunSuccess(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	r := run(t, `
tree:
  title: all
  seq:
    - {title: hello, args: [sh, -c, "echo hi; echo there"]}
    - {title: allowed to fail, on_error: success, args: [sh, -c, "exit 1"]}
`, nil)
	r.check(t, ExitSuccess, []string{"hello           | hi\nhello           | there\n"},
		[]string{"hello: Running → Success\n", "all: Running → Success\n", "The run ended after ", ": Success.\n"})
	if strings.Contains(r.stderr, "Failed:") {
		t.Errorf("there are failed nodes:\n%s", r.stderr)
	}
}

// on_error: paused fails: nobody decides
func TestRunFailed(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	r := run(t, `
tree:
  seq:
    - {title: build, on_error: paused, args: [sh, -c, "echo compiling; exit 3"]}
    - {title: deploy, args: ["true"]}
`, nil)
	r.check(t, ExitFailed, []string{"build  | compiling\n"}, []string{
		"WARN build: Running → Failed (on_error is paused, but nobody can decide: the tree runs unattended)\n",
		": Failed.\nFailed:\n  build: exit code 3\n",
	})
	if strings.Contains(r.stderr, "deploy: starting") {
		t.Errorf("deploy is started:\n%s", r.stderr)
	}
}

// A node that runs longer than its timeout is stopped with Ctrl+C (through the runner), and it fails: it does not hold
// up the run
func TestRunTimeout(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	r := run(t, `
tree:
  seq:
    - {title: hang, timeout: 1s, on_error: paused, args: [sh, -c, "echo waiting; sleep 100"]}
    - {title: deploy, args: ["true"]}
`, nil)
	r.check(t, ExitFailed, []string{"hang   | waiting\nhang   | ^C\n"}, []string{
		"WARN hang: timed out after 1s, typing Ctrl+C\n",
		"WARN hang: Running → Failed (timed out after 1s; on_error is paused, but nobody can decide: the tree runs " +
			"unattended)\n",
		": Failed.\nFailed:\n  hang: timed out after 1s, ",
	})
	if strings.Contains(r.stderr, "deploy: starting") {
		t.Errorf("deploy is started:\n%s", r.stderr)
	}
}

// The run stops when nothing runs and nothing can be started: the frozen hosts of a rolling upgrade are listed
func TestRunStopped(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	r := run(t, `
tree:
  title: upgrade
  max_proc: 1
  children_on_error: [paused, freeze]
  for_vars:
    host: [web01, web02, web03]
  par:
    - title: "{host} upgrade"
      children_on_error: failed
      seq:
        - {title: "{host} step", args: [sh, -c, "test {host} != web01"]}
`, nil)
	r.check(t, ExitStopped, nil, []string{
		"The run stopped after ",
		": nothing runs, and nothing can be started.\nWaiting for:\n  web02 upgrade: frozen (by on_error)\n" +
			"  web03 upgrade: frozen (by on_error)\nFailed:\n  web01 step: exit code 1\n",
	})
}

// A signal terminates the processes
func TestRunInterrupted(t *testing.T) {
	skipOnWindows(t, "needs sleep")
	t.Parallel()
	sigs := make(chan os.Signal, 1)
	go func() {
		time.Sleep(time.Second)
		sigs <- os.Interrupt
	}()
	r := run(t, `
tree:
  par:
    - {title: long, args: [sleep, "100"]}
`, sigs)
	r.check(t, 130, nil, []string{"SIGINT: terminating the processes", "The run was interrupted after ",
		"(SIGINT).\nFailed:\n  long: "})
}

// --check only loads the tree, the errors of the tree and a locked lock file have their exit codes
const gatedTree = `
tree:
  title: upgrade
  status: frozen
  seq:
    - {title: dev, args: [sh, -c, "echo dev done"]}
    - title: prod
      status: frozen
      seq:
        - {title: prod step, args: [sh, -c, "echo prod done"]}
`

// --thaw opens the gates (status: frozen) of the tree file, a gate inside a thawed one stays frozen
func TestRunThaw(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	thaw := func(names ...string) func(*config.HeadlessCLIArgs) {
		return func(a *config.HeadlessCLIArgs) { a.Thaw = names }
	}
	r := run(t, gatedTree, nil)
	r.check(t, ExitStopped, nil, []string{"Waiting for:\n  upgrade: frozen (status: frozen)\n"})
	if r.stdout != "" {
		t.Errorf("a frozen node is run:\n%s", r.stdout)
	}
	r = run(t, gatedTree, nil, thaw("upgrade"))
	r.check(t, ExitStopped, []string{"dev       | dev done\n"}, []string{"upgrade: thawed (--thaw)\n",
		"Waiting for:\n  prod: frozen (status: frozen)\n"})
	r = run(t, gatedTree, nil, thaw("upgrade", "prod"))
	r.check(t, ExitSuccess, []string{"dev       | dev done\n", "prod step | prod done\n"}, nil)
	run(t, gatedTree, nil, thaw("dev")).check(t, ExitError, nil,
		[]string{"--thaw: upgrade › dev is frozen because upgrade is frozen (status: frozen): thaw that one\n"})
	run(t, gatedTree, nil, thaw("nothing")).check(t, ExitError, nil,
		[]string{`--thaw: no node is "nothing" (its id, title or path)` + "\n"})
}

// --output failed writes the output of the nodes that fail (when they fail), only the end of a long one; --output none
// writes nothing, the events and the summary are on stderr
func TestRunOutputModes(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	const tree = `
tree:
  par:
    - {title: good, args: [sh, -c, "echo fine"]}
    - {title: bad, args: [sh, -c, "echo broken; exit 1"]}
    - {title: long, args: [sh, -c, "seq 1 300000; exit 2"]}
`
	output := func(mode string) func(*config.HeadlessCLIArgs) {
		return func(a *config.HeadlessCLIArgs) { a.Output = mode }
	}
	summary := []string{"WARN bad: exited with code 1", "Failed:\n  bad: exit code 1\n  long: exit code 2\n"}
	r := run(t, tree, nil, output(OutputFailed))
	r.check(t, ExitFailed, []string{"bad  | broken\n", "long | 300000\n"}, summary)
	if strings.Contains(r.stdout, "fine") {
		t.Errorf("the output of a node that did not fail is written:\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "long | (") || !strings.Contains(r.stdout, " earlier lines are not shown)\n") ||
		strings.Contains(r.stdout, "long | 1\n") {
		t.Errorf("the beginning of a long output is written, or it is not told that it is missing:\n%.300s",
			r.stdout)
	}
	r = run(t, tree, nil, output(OutputNone))
	r.check(t, ExitFailed, nil, summary)
	if r.stdout != "" {
		t.Errorf("the output is written:\n%.300s", r.stdout)
	}
}

// The lock property of the root node locks the tree like --lock
func TestRunLockProperty(t *testing.T) {
	t.Parallel()
	lockPath := filepath.Join(t.TempDir(), "tree.lock")
	lock, err := lockfile.Acquire(lockPath, "the test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	r := run(t, "tree:\n  lock: "+lockPath+"\n  args: [sh, -c, \"echo running\"]\n", nil)
	r.check(t, app.ExitLocked, nil, nil)
	if r.stdout != "" {
		t.Errorf("the tree is run:\n%s", r.stdout)
	}
}

// When one file of a lock list is held, the tree is not run, and the other files are not left locked. --check accepts
// the list, and does not lock.
func TestRunLockList(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, held := filepath.Join(dir, "a.lock"), filepath.Join(dir, "b.lock")
	lock, err := lockfile.Acquire(held, "the test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	tree := "tree:\n  lock:\n    - " + held + "\n    - " + first + "\n  args: [sh, -c, \"echo running\"]\n"
	r := run(t, tree, nil)
	r.check(t, app.ExitLocked, nil, nil)
	if r.stdout != "" {
		t.Errorf("the tree is run:\n%s", r.stdout)
	}
	l, err := lockfile.Acquire(first, "the test")
	if err != nil {
		t.Errorf("the other file is not released: %v", err)
	}
	_ = l.Release()
	run(t, tree, nil, func(a *config.HeadlessCLIArgs) { a.Check = true }).check(t, ExitSuccess, nil, nil)

	_ = lock.Release()
	run(t, tree, nil).check(t, ExitSuccess, nil, nil)
}

func TestRunErrors(t *testing.T) {
	t.Parallel()
	check := func(a *config.HeadlessCLIArgs) { a.Check = true }
	run(t, "tree:\n  args: [\"true\"]\n", nil, check).check(t, ExitSuccess, nil, nil)
	run(t, "tree:\n  args: [\"true\"]\n  unknown: 1\n", nil).check(t, ExitError, nil, nil)

	lockPath := filepath.Join(t.TempDir(), "tree.lock")
	lock, err := lockfile.Acquire(lockPath, "the test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	r := run(t, "tree:\n  args: [\"true\"]\n", nil, func(a *config.HeadlessCLIArgs) { a.Lock = lockPath })
	r.check(t, app.ExitLocked, nil, nil)
	if r.stdout != "" {
		t.Errorf("the tree is run:\n%s", r.stdout)
	}
}

// A node waits for its lock file while another runtree holds it (the run does not stop), and lock_timeout makes it
// fail. The variables of --var and --vars-file are set, and the shared lock is held.
func TestRunFileLocksAndVars(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Parallel()
	dir := t.TempDir()
	buildLock, devLock := filepath.Join(dir, "build.lock"), filepath.Join(dir, "dev.lock")
	settings := filepath.Join(dir, "settings.yml")
	if err := os.WriteFile(settings, []byte("deploy: {name: blog, branch: release}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tree := `
tree:
  shared_lock: ` + devLock + `
  def_vars: {name: shop, branch: main, wait: 20s}
  seq:
    - title: build
      xlocks: ["file:` + buildLock + `"]
      lock_timeout: !expr vars.wait
      args: [sh, -c, "echo building {name} from {branch}"]
`
	lock, err := lockfile.Acquire(buildLock, "bela@host, node build")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	opts := func(a *config.HeadlessCLIArgs) {
		a.VarsFile = []string{settings + "#/deploy"}
		a.Var = []string{"branch=hotfix"}
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		// a tree with this lock does not start while the run holds it shared
		if l, err := lockfile.Acquire(devLock, "the big tree"); err == nil {
			_ = l.Release()
			t.Error("the shared lock is not held")
		}
		_ = lock.Release()
	}()
	r := run(t, tree, nil, opts)
	r.check(t, ExitSuccess, []string{"building blog from hotfix"}, []string{
		"build: waiting for the lock file " + buildLock + " (for 20s at most): it is locked, the lock file says: pid ",
		"bela@host, node build", "build: locked the file " + buildLock + " after waiting for "})

	lock, err = lockfile.Acquire(buildLock, "bela@host, node build")
	if err != nil {
		t.Fatalf("the lock file is not released after the run: %v", err)
	}
	defer func() { _ = lock.Release() }()
	r = run(t, tree, nil, func(a *config.HeadlessCLIArgs) { a.Var = []string{"wait=0"} })
	r.check(t, ExitFailed, nil, []string{"build: could not lock the file " + buildLock + " (lock_timeout is 0, it does " +
		"not wait): it is locked, the lock file says: pid ", "The run ended after", "build: could not start: could not " +
		"lock the file"})
	if r.stdout != "" {
		t.Errorf("the node is run:\n%s", r.stdout)
	}
	// a wrong option is an error of the command line (the message is on the stderr of the process)
	r = run(t, tree, nil, func(a *config.HeadlessCLIArgs) { a.Var = []string{"nmae=x"} })
	r.check(t, ExitError, nil, nil)
	r = run(t, tree, nil, func(a *config.HeadlessCLIArgs) { a.VarsFile = []string{settings + "#/nothing"} })
	r.check(t, ExitError, nil, nil)
}
