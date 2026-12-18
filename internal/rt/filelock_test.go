package rt

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nagylzs/runtree/internal/lockfile"
)

// fastFileLockRetry makes the nodes try their lock files again soon
func fastFileLockRetry(t *testing.T) {
	t.Helper()
	old := fileLockRetry
	fileLockRetry = 30 * time.Millisecond
	t.Cleanup(func() { fileLockRetry = old })
}

// fileLockTree loads a tree whose source has %s for a directory of lock files, and returns the directory
func fileLockTree(t *testing.T, source string) (*Tree, string) {
	t.Helper()
	dir := t.TempDir()
	// with slashes: a backslash of a Windows path is an escape in a quoted YAML string
	tree := loadTestTree(t, strings.ReplaceAll(source, "%s", filepath.ToSlash(dir)))
	tree.SetTerminalHelper(&ptyTerminalHelper{})
	tree.SetLockHolder("gandalf@host", "/trees/deploy.rt.yaml")
	return tree, dir
}

// holdFile locks a file like another runtree does, and returns the function that releases it
func holdFile(t *testing.T, path string, holder string) func() {
	t.Helper()
	l, err := lockfile.Acquire(path, holder)
	if err != nil {
		t.Fatalf("could not lock %s: %v", path, err)
	}
	t.Cleanup(func() { _ = l.Release() })
	return func() { _ = l.Release() }
}

// fileFree tells if another process could lock the file now
func fileFree(t *testing.T, path string) bool {
	t.Helper()
	l, err := lockfile.Acquire(path, "the test")
	if err != nil {
		return false
	}
	_ = l.Release()
	return true
}

// scheduleUntil runs schedule cycles until done says so (it is called with the tree locked for reading)
func scheduleUntil(t *testing.T, tree *Tree, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		tree.schedule()
		tree.RLock("scheduleUntil")
		ok := done()
		tree.RUnlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

func nodeStatus(tree *Tree, id string) string {
	tree.RLock("nodeStatus")
	defer tree.RUnlock()
	return StatusName(tree.NodeById[id].Status)
}

// The path of a lock file is made absolute (relative to the tree file) and clean, so two spellings are one lock
func TestFileLockNames(t *testing.T) {
	tree := loadTestTree(t, `
tree:
  id: root
  vars: {host: web01}
  par:
    - {id: a, xlocks: ["file:host_{host}.lock", db], args: ["true"]}
    - {id: b, xlocks: ["file:./sub/../host_web01.lock"], args: ["true"]}
    - id: c
      rlocks: ["file:shared.lock"]
      par:
        - {id: c1, args: ["true"]}
`)
	want := FileLockPrefix + filepath.Join(tree.dir, "host_web01.lock")
	for _, id := range []string{"a", "b"} {
		if n := tree.NodeById[id]; !n.Calculated.XLocks.Contains(want) || !n.HasFileLocks() {
			t.Errorf("the xlocks of %s are %v, want %s", id, n.Calculated.XLocks.List(), want)
		}
	}
	if got := tree.NodeById["a"].fileLocksOf(); !slices.Equal(got, []string{want}) {
		t.Errorf("the lock files of a are %v", got)
	}
	shared := FileLockPrefix + filepath.Join(tree.dir, "shared.lock")
	if got := tree.NodeById["c1"].fileLocksOf(); !slices.Equal(got, []string{shared}) {
		t.Errorf("the inherited lock files of c1 are %v", got)
	}
	if tree.NodeById["root"].HasFileLocks() {
		t.Error("the root has lock files")
	}
	// inside the run it is a lock name like the others
	s := schedTree{t, tree}
	s.expect("a")
	s.run("a")
	s.expect("c1") // b is blocked by a
}

func TestFileLockErrors(t *testing.T) {
	for _, c := range []struct{ name, source, want string }{
		{"no file", `
tree:
  xlocks: ["file:"]
  args: ["true"]
`, `invalid xlocks: "file:" has no file (e.g. file:locks/build.lock)`},
		{"no directory", `
tree:
  rlocks: ["file:missing/build.lock"]
  args: ["true"]
`, "invalid rlocks: the directory of the lock file %s/missing/build.lock does not exist"},
		{"the lock of the tree", `
tree:
  lock: [other.lock, run.lock]
  seq:
    - title: build
      xlocks: ["file:./run.lock"]
      args: ["true"]
`, "invalid xlocks: %s/run.lock is a lock file of the whole run (lock, shared_lock, --lock or --shared-lock), the " +
			"node would wait for its own run"},
		{"the shared lock of the tree", `
tree:
  shared_lock: dev.lock
  seq:
    - title: build
      xlocks: ["file:dev.lock"]
      args: ["true"]
`, "invalid xlocks: %s/dev.lock is a lock file of the whole run"},
		{"shared_lock below the root", `
tree:
  seq:
    - title: build
      shared_lock: dev.lock
      args: ["true"]
`, "only the root node can have a shared_lock (it is a lock of the whole tree)"},
		{"lock_timeout without a unit", `
tree:
  lock_timeout: 1800
  args: ["true"]
`, "invalid lock_timeout: 1800 has no unit (e.g. 1800s or 1800m)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			fn := filepath.Join(dir, "tree.yaml")
			if err := os.WriteFile(fn, []byte(c.source), 0600); err != nil {
				t.Fatal(err)
			}
			sources := NewSources()
			_, filename, err := AddTree(fn, sources)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ParseToDom(sources, filename, 30)
			want := strings.ReplaceAll(c.want, "%s", filepath.ToSlash(dir))
			if err == nil || !strings.Contains(filepath.ToSlash(err.Error()), want) {
				t.Errorf("the error is %v, want %q", err, want)
			}
		})
	}
	// the lock files of the command line
	dir := t.TempDir()
	fn := filepath.Join(dir, "tree.yaml")
	source := "tree:\n  xlocks: [\"file:cli.lock\"]\n  args: [\"true\"]\n"
	if err := os.WriteFile(fn, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	sources := NewSources()
	sources.RunLocks = []string{filepath.Join(dir, "sub", "..", "cli.lock")}
	_, filename, _ := AddTree(fn, sources)
	if _, err := ParseToDom(sources, filename, 30); err == nil ||
		!strings.Contains(err.Error(), "cli.lock is a lock file of the whole run") {
		t.Errorf("the error with --lock is %v", err)
	}
}

func TestLockTimeoutInherited(t *testing.T) {
	tree := loadTestTree(t, `
tree:
  id: root
  par:
    - {id: forever, args: ["true"]}
    - id: group
      lock_timeout: 30m
      vars: {wait: "90s"}
      seq:
        - {id: inherits, args: ["true"]}
        - {id: own, lock_timeout: !expr vars.wait, args: ["true"]}
        - {id: none, lock_timeout: 0, args: ["true"]}
`)
	for id, want := range map[string]time.Duration{"root": -1, "forever": -1, "group": 30 * time.Minute,
		"inherits": 30 * time.Minute, "own": 90 * time.Second, "none": 0} {
		if got := tree.NodeById[id].LockTimeout; got != want {
			t.Errorf("the lock_timeout of %s is %v, want %v", id, got, want)
		}
	}
}

// A node waits while another runtree holds its lock file (another node is started meanwhile), then it runs with the
// file locked, and it releases the file when it is finished
func TestFileLockWaits(t *testing.T) {
	skipOnWindows(t, "needs sleep and the terminal socket")
	fastFileLockRetry(t)
	tree, dir := fileLockTree(t, `
tree:
  id: root
  par:
    - {id: build, title: build it, xlocks: ["file:%s/build.lock"], args: [sleep, "0.3"]}
    - {id: other, args: [sleep, "0.1"]}
`)
	path := filepath.Join(dir, "build.lock")
	release := holdFile(t, path, "bela@host since 10:30, tree /trees/other.yaml, node build (root › build)")
	seq := lastSeq(tree)
	tree.schedule()
	tree.RLock("TestFileLockWaits")
	build, other := tree.NodeById["build"], tree.NodeById["other"]
	w := build.FileWait
	wantHolder := fmt.Sprintf("pid %d, bela@host since 10:30, tree /trees/other.yaml, node build (root › build)",
		os.Getpid())
	if w == nil || w.Path != path || w.Holder != wantHolder {
		t.Errorf("the wait of build is %+v", w)
	}
	if !build.Blocked || build.SchedulerMessage != "blocked: file lock" || build.Status != StatusWaiting {
		t.Errorf("build is %s, blocked %v, %q", StatusName(build.Status), build.Blocked, build.SchedulerMessage)
	}
	if other.Starts != 1 {
		t.Errorf("the other node is started %d times in the cycle where build waits", other.Starts)
	}
	tree.RUnlock()
	checkEvents(t, tree, seq,
		"build file-lock-wait INFO waiting for the lock file "+path+": it is locked, the lock file says: "+wantHolder,
		"other start INFO starting: sleep 0.1",
		"other status INFO Waiting → Running",
		"root status INFO Waiting → Running")

	// it tries again, and it does not log the wait again
	time.Sleep(100 * time.Millisecond)
	tree.schedule()
	if n := len(eventTexts(tree, seq)); n > 6 {
		t.Errorf("the events while it waits:\n%s", strings.Join(eventTexts(tree, seq), "\n"))
	}
	if st := nodeStatus(tree, "build"); st != "Waiting" {
		t.Fatalf("build is %s while the file is locked", st)
	}

	release()
	scheduleUntil(t, tree, "build runs", func() bool { return build.Status == StatusRunning })
	if fileFree(t, path) {
		t.Error("the file is not locked while build runs")
	}
	content, _ := os.ReadFile(path)
	lines := strings.Split(string(content), "\n")
	if len(lines) != 3 || lines[0] != fmt.Sprint(os.Getpid()) || !strings.HasPrefix(lines[1], "gandalf@host since ") ||
		!strings.HasSuffix(lines[1], ", tree /trees/deploy.rt.yaml, node build it (root › build it)") {
		t.Errorf("the lock file has %q", content)
	}
	tree.RLock("TestFileLockWaits")
	if build.FileWait != nil || build.Blocked {
		t.Errorf("build runs, but it waits: %+v", build.FileWait)
	}
	if held := tree.HeldFileLocks(true); !slices.Equal(held, []string{path}) {
		t.Errorf("the tree holds %v", held)
	}
	tree.RUnlock()
	found := false
	for _, e := range eventTexts(tree, seq) {
		if strings.HasPrefix(e, "build file-locked INFO locked the file "+path+" after waiting for ") {
			found = true
		}
	}
	if !found {
		t.Errorf("no event of the lock:\n%s", strings.Join(eventTexts(tree, seq), "\n"))
	}

	scheduleUntil(t, tree, "the tree finishes", func() bool { return StatusFinished(tree.Root.Status) })
	if st := nodeStatus(tree, "root"); st != "Success" {
		t.Errorf("the root is %s", st)
	}
	if !fileFree(t, path) {
		t.Error("the file is locked after build is finished")
	}
	tree.RLock("TestFileLockWaits")
	defer tree.RUnlock()
	if held := tree.HeldFileLocks(true); len(held) != 0 {
		t.Errorf("the tree still holds %v", held)
	}
}

// Two runs (two trees) with the same lock file: the node of the second one waits for the node of the first one
func TestFileLockBetweenRuns(t *testing.T) {
	skipOnWindows(t, "needs sleep and the terminal socket")
	fastFileLockRetry(t)
	dir := t.TempDir()
	source := strings.ReplaceAll(`
tree:
  id: root
  seq:
    - id: deploy
      title: deploy on web01
      xlocks: ["file:%s/host_web01.lock"]
      seq:
        - {id: stop, args: [sleep, "0.2"]}
        - {id: start, args: [sleep, "0.2"]}
`, "%s", filepath.ToSlash(dir))
	first, second := loadTestTree(t, source), loadTestTree(t, source)
	for i, tree := range []*Tree{first, second} {
		tree.SetTerminalHelper(&ptyTerminalHelper{})
		tree.SetLockHolder(fmt.Sprintf("user%d@host", i+1), "/trees/deploy.rt.yaml")
	}
	first.schedule()
	second.schedule()
	if st := nodeStatus(first, "deploy"); st != "Running" {
		t.Fatalf("deploy of the first run is %s", st)
	}
	second.RLock("TestFileLockBetweenRuns")
	w := second.NodeById["deploy"].FileWait
	if w == nil || !strings.Contains(w.Holder, "user1@host since ") ||
		!strings.HasSuffix(w.Holder, "node deploy on web01 (root › deploy on web01)") {
		t.Errorf("the wait of the second run is %+v", w)
	}
	if n := second.NodeById["stop"].Starts; n != 0 {
		t.Errorf("stop of the second run is started")
	}
	second.RUnlock()
	// the seq node holds the file between its sub-nodes too, until it is finished
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		first.schedule()
		second.schedule()
		firstDone := StatusFinished(firstStatus(first, "deploy"))
		second.RLock("TestFileLockBetweenRuns")
		starts := second.NodeById["stop"].Starts
		second.RUnlock()
		if !firstDone && starts > 0 {
			t.Fatal("the second run started while the first one holds the file")
		}
		if firstDone && nodeStatus(second, "root") == "Success" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the runs did not finish: %s, %s", nodeStatus(first, "root"), nodeStatus(second, "root"))
		}
	}
	if !fileFree(t, filepath.Join(dir, "host_web01.lock")) {
		t.Error("the file is locked after the runs")
	}
}

func firstStatus(tree *Tree, id string) Status {
	tree.RLock("firstStatus")
	defer tree.RUnlock()
	return tree.NodeById[id].Status
}

// All or nothing: a node does not hold a lock file while it (or a node that would start with it) waits for another one
func TestFileLockAllOrNothing(t *testing.T) {
	fastFileLockRetry(t)
	tree, dir := fileLockTree(t, `
tree:
  id: root
  par:
    - id: group
      rlocks: ["file:%s/a.lock"]
      seq:
        - {id: two, xlocks: ["file:%s/b.lock", "file:%s/c.lock"], args: ["true"]}
`)
	a, b, c := filepath.Join(dir, "a.lock"), filepath.Join(dir, "b.lock"), filepath.Join(dir, "c.lock")
	release := holdFile(t, c, "other")
	tree.Lock("TestFileLockAllOrNothing")
	tree.Root.updateStatusesDown(true)
	tree.Root.updateBlockedAll(true)
	two := tree.NodeById["two"]
	if n := tree.findRunnable(tree.Root); n != two {
		t.Fatalf("the runnable node is %v", n)
	}
	if waits := tree.lockFiles(two); waits != two || two.FileWait == nil || two.FileWait.Path != c {
		t.Errorf("%v waits: %+v", waits, two.FileWait)
	}
	if held := tree.HeldFileLocks(true); len(held) != 0 {
		t.Errorf("the tree holds %v while it waits for c", held)
	}
	if n := tree.findRunnable(tree.Root); n != nil {
		t.Errorf("%s is runnable while it waits", n.Id)
	}
	tree.UnLock()
	if !fileFree(t, a) || !fileFree(t, b) {
		t.Error("a file is locked while the node waits for another one")
	}
	release()
	time.Sleep(2 * fileLockRetry)
	tree.Lock("TestFileLockAllOrNothing")
	defer tree.UnLock()
	tree.Root.updateBlockedAll(true)
	if waits := tree.lockFiles(two); waits != nil {
		t.Fatalf("%s waits after the release: %+v", waits.Id, waits.FileWait)
	}
	if held := tree.HeldFileLocks(true); !slices.Equal(held, []string{a, b, c}) {
		t.Errorf("the tree holds %v", held)
	}
	// they are held by the nodes that hold the names in the run; the start did not happen, so they are released
	tree.releaseUnusedFileLocks()
	if held := tree.HeldFileLocks(true); len(held) != 0 {
		t.Errorf("the tree holds %v without a running node", held)
	}
}

// lock_timeout limits the wait: the node fails (its on_error decides), the message tells who holds the file. A reset
// lets it try again.
func TestFileLockTimeout(t *testing.T) {
	skipOnWindows(t, "needs sleep and the terminal socket")
	fastFileLockRetry(t)
	tree, dir := fileLockTree(t, `
tree:
  id: root
  par:
    - id: deploy
      xlocks: ["file:%s/host.lock"]
      lock_timeout: 150ms
      seq:
        - {id: step, args: [sleep, "0.1"]}
    - {id: now, xlocks: ["file:%s/host.lock"], lock_timeout: 0, on_error: success, args: ["true"]}
`)
	path := filepath.Join(dir, "host.lock")
	release := holdFile(t, path, "bela@host")
	seq := lastSeq(tree)
	began := time.Now()
	tree.schedule()
	// lock_timeout: 0 does not wait
	if st := nodeStatus(tree, "now"); st != "Success" { // its on_error
		t.Errorf("the node that does not wait is %s", st)
	}
	wantNow := fmt.Sprintf("now file-lock-failed ERROR could not lock the file %s (lock_timeout is 0, it does not "+
		"wait): it is locked, the lock file says: pid %d, bela@host", path, os.Getpid())
	if events := eventTexts(tree, seq); !slices.Contains(events, wantNow) {
		t.Errorf("%q is not in the events:\n%s", wantNow, strings.Join(events, "\n"))
	}
	deploy := tree.NodeById["deploy"]
	scheduleUntil(t, tree, "deploy fails", func() bool { return deploy.Status == StatusFailed })
	if d := time.Since(began); d < 150*time.Millisecond || d > 3*time.Second {
		t.Errorf("it failed after %s", d)
	}
	want := fmt.Sprintf("deploy file-lock-failed ERROR could not lock the file %s in 150ms (lock_timeout): it is "+
		"locked, the lock file says: pid %d, bela@host", path, os.Getpid())
	if events := eventTexts(tree, seq); !slices.Contains(events, want) {
		t.Errorf("%q is not in the events:\n%s", want, strings.Join(events, "\n"))
	}
	tree.Lock("TestFileLockTimeout")
	if deploy.FileWait != nil || deploy.LockError == "" || tree.NodeById["step"].Starts != 0 {
		t.Errorf("deploy: wait %+v, error %q", deploy.FileWait, deploy.LockError)
	}
	if st := tree.Root.Status; st != StatusFailed {
		t.Errorf("the root is %s", StatusName(st))
	}
	// it tries again after a reset
	if _, ok := deploy.AllowedManualOps(true, false)[OpResetToWaiting]; !ok {
		t.Error("deploy cannot be reset")
	}
	_, err := deploy.PerformOp(OpResetToWaiting, true, false, true, nil)
	if err != nil || deploy.Status != StatusWaiting || deploy.LockError != "" {
		t.Errorf("after the reset: %v, %s, %q", err, StatusName(deploy.Status), deploy.LockError)
	}
	tree.UnLock()
	release()
	scheduleUntil(t, tree, "deploy succeeds", func() bool { return deploy.Status == StatusSuccess })
}

// A node that is paused by its on_error because of its lock file has no locks; running a node below it tries again
func TestFileLockTimeoutPaused(t *testing.T) {
	skipOnWindows(t, "needs sleep and the terminal socket")
	tree, dir := fileLockTree(t, `
tree:
  id: root
  par:
    - id: deploy
      xlocks: ["file:%s/host.lock", host]
      lock_timeout: 0
      on_error: paused
      seq:
        - {id: step, args: [sleep, "0.1"]}
    - {id: same, xlocks: [host], args: [sleep, "0.1"]}
`)
	path := filepath.Join(dir, "host.lock")
	release := holdFile(t, path, "bela@host")
	seq := lastSeq(tree)
	tree.schedule()
	if st := nodeStatus(tree, "deploy"); st != "Paused" {
		t.Fatalf("deploy is %s", st)
	}
	for _, e := range eventTexts(tree, seq) {
		if strings.Contains(e, "acquired") || strings.Contains(e, "without its lock file") {
			t.Errorf("the paused node has locks: %s", e)
		}
	}
	same := tree.NodeById["same"]
	scheduleUntil(t, tree, "the node with the same lock name runs", func() bool { return same.Starts == 1 })
	scheduleUntil(t, tree, "it finishes", func() bool { return same.Status == StatusSuccess })

	// an operation does not wait for a lock file
	step, deploy := tree.NodeById["step"], tree.NodeById["deploy"]
	tree.Lock("TestFileLockTimeoutPaused")
	_, err := step.PerformOp(OpRun, true, false, true, nil)
	tree.UnLock()
	if err == nil || !strings.Contains(err.Error(), "cannot acquire locks: "+path+" is locked, the lock file says: ") {
		t.Errorf("the error of running the step is %v", err)
	}
	release()
	tree.Lock("TestFileLockTimeoutPaused")
	_, err = step.PerformOp(OpRun, true, false, true, nil)
	if err != nil || deploy.Status != StatusRunning || deploy.LockError != "" {
		t.Errorf("after the release: %v, deploy is %s (%q)", err, StatusName(deploy.Status), deploy.LockError)
	}
	if held := tree.HeldFileLocks(true); !slices.Equal(held, []string{path}) {
		t.Errorf("the tree holds %v", held)
	}
	tree.UnLock()
	scheduleUntil(t, tree, "deploy finishes", func() bool { return deploy.Status == StatusSuccess })
	if !fileFree(t, path) {
		t.Error("the file is locked after deploy is finished")
	}
}

// An unattended run does not end while a node waits for a lock file: only lock_timeout ends the wait
func TestFileLockUnattended(t *testing.T) {
	fastFileLockRetry(t)
	tree, dir := fileLockTree(t, `
tree:
  id: root
  seq:
    - {id: build, xlocks: ["file:%s/build.lock"], lock_timeout: 200ms, args: ["true"]}
`)
	tree.SetUnattended()
	holdFile(t, filepath.Join(dir, "build.lock"), "bela@host")
	ended := func() bool {
		select {
		case <-tree.Ended():
			return true
		default:
			return false
		}
	}
	for i := 0; i < 3; i++ {
		tree.schedule()
		if ended() {
			t.Fatalf("the run ended while the node waits for the lock file (cycle %d)", i+1)
		}
		time.Sleep(20 * time.Millisecond)
	}
	tree.RLock("TestFileLockUnattended")
	reason := tree.NodeById["build"].holdReason()
	tree.RUnlock()
	if want := "waits for the lock file " + filepath.Join(dir, "build.lock"); reason != want {
		t.Errorf("the hold reason is %q, want %q", reason, want)
	}
	for deadline := time.Now().Add(5 * time.Second); !ended(); time.Sleep(20 * time.Millisecond) {
		tree.schedule()
		if time.Now().After(deadline) {
			t.Fatal("the run did not end after lock_timeout")
		}
	}
	if end := tree.End(); end.Stopped || end.Status != StatusFailed {
		t.Errorf("the end is %+v", end)
	}
}
