package lockfile

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const holdEnv = "LOCKFILE_TEST_HOLD"
const holdSharedEnv = "LOCKFILE_TEST_SHARED"

// When the test binary is started with holdEnv, it holds the lock of that file until it is killed
func TestMain(m *testing.M) {
	if path := os.Getenv(holdEnv); path != "" {
		acquire := Acquire
		if os.Getenv(holdSharedEnv) != "" {
			acquire = AcquireShared
		}
		if _, err := acquire(path, "the helper"); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("locked")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAcquireRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.lock")
	l, err := Acquire(path, "gandalf@host since 10:30, tree /trees/upgrade.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%d\ngandalf@host since 10:30, tree /trees/upgrade.yaml\n", os.Getpid())
	if content, _ := os.ReadFile(path); string(content) != want {
		t.Errorf("the content is %q", content)
	}
	// another open file, like another process
	_, err = Acquire(path, "other")
	var locked *LockedError
	if !errors.As(err, &locked) || locked.Holder != want {
		t.Fatalf("the error is %v", err)
	}
	if got := err.Error(); got != fmt.Sprintf("%s is locked, the lock file says: pid %d, gandalf@host since 10:30, "+
		"tree /trees/upgrade.yaml", path, os.Getpid()) {
		t.Errorf("the message is %q", got)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	l2, err := Acquire(path, "second")
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	_ = l2.Release()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the lock file is deleted: %v", err)
	}
}

// startHolder starts a process that holds the lock of path (exclusively, or shared) until it is killed
func startHolder(t *testing.T, path string, shared bool) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), holdEnv+"="+path)
	if shared {
		cmd.Env = append(cmd.Env, holdSharedEnv+"=1")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "locked\n" {
		t.Fatalf("the helper says %q", line)
	}
	return cmd
}

// The lock is released when its holder is killed, the stale content does not matter
func TestReleasedWhenKilled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.lock")
	cmd := startHolder(t, path, false)
	var err error
	_, err = Acquire(path, "test")
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("pid %d, the helper", cmd.Process.Pid)) {
		t.Fatalf("the error is %v", err)
	}
	_ = cmd.Process.Kill() // SIGKILL
	_ = cmd.Wait()
	l, err := Acquire(path, "test")
	if err != nil {
		t.Fatalf("after the kill: %v", err)
	}
	_ = l.Release()
}

// A file that the user cannot write can be locked too, its content stays
func TestReadOnlyFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write the file")
	}
	path := filepath.Join(t.TempDir(), "tree.lock")
	if err := os.WriteFile(path, []byte("1\nsomeone\n"), 0444); err != nil {
		t.Fatal(err)
	}
	l, err := Acquire(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if content, _ := os.ReadFile(path); string(content) != "1\nsomeone\n" {
		t.Errorf("the content is %q", content)
	}
	if _, err := Acquire(path, "other"); err == nil {
		t.Error("it is not locked")
	}
}

// Any number of holders can lock a file shared, and nobody can lock it exclusively meanwhile
func TestShared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dev.lock")
	if err := os.WriteFile(path, []byte("1\nan earlier holder\n"), 0666); err != nil {
		t.Fatal(err)
	}
	a, err := AcquireShared(path, "anna@host since 10:30, tree /trees/a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := AcquireShared(path, "bela@host since 10:31,\ntree /trees/b.yaml") // another open file, like another process
	if err != nil {
		t.Fatalf("the second shared lock: %v", err)
	}
	pid := os.Getpid()
	// the first holder removed the content of the earlier holders, the second one appended its line
	want := fmt.Sprintf("shared %d anna@host since 10:30, tree /trees/a.yaml\nshared %d bela@host since 10:31, tree "+
		"/trees/b.yaml\n", pid, pid)
	if content, _ := os.ReadFile(path); string(content) != want {
		t.Errorf("the content is %q", content)
	}
	_, err = Acquire(path, "exclusive")
	var locked *LockedError
	if !errors.As(err, &locked) {
		t.Fatalf("the error is %v", err)
	}
	if got, want := err.Error(), fmt.Sprintf("%s is locked, the lock file says: shared by pid %d, anna@host since "+
		"10:30, tree /trees/a.yaml; pid %d, bela@host since 10:31, tree /trees/b.yaml", path, pid, pid); got != want {
		t.Errorf("the message is %q", got)
	}
	_ = a.Release()
	if _, err := Acquire(path, "exclusive"); err == nil {
		t.Fatal("it is locked exclusively while it is held shared")
	}
	_ = b.Release()
	l, err := Acquire(path, "exclusive")
	if err != nil {
		t.Fatalf("after the releases: %v", err)
	}
	defer l.Release()
	if content, _ := os.ReadFile(path); string(content) != fmt.Sprintf("%d\nexclusive\n", pid) {
		t.Errorf("the content of the exclusive holder is %q", content)
	}
	// an exclusive holder refuses the shared ones, soon
	began := time.Now()
	_, err = AcquireShared(path, "late")
	if !errors.As(err, &locked) || !strings.Contains(err.Error(), fmt.Sprintf("pid %d, exclusive", pid)) {
		t.Fatalf("the error of the shared lock is %v", err)
	}
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("it was refused after %s", d)
	}
}

// The lines of the shared holders that exited are ignored, and a holder of another process is told
func TestSharedHolders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dev.lock")
	cmd := startHolder(t, path, true)
	// a holder that was killed could not remove its line; no process has this pid
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("shared 2147483646 gone@host\n")
	_ = f.Close()
	l, err := AcquireShared(path, "test")
	if err != nil {
		t.Fatalf("shared with another process: %v", err)
	}
	_ = l.Release()
	_, err = Acquire(path, "exclusive")
	var locked *LockedError
	if !errors.As(err, &locked) {
		t.Fatalf("the error is %v", err)
	}
	// the line of this process stays after the release, while the others hold the file
	want := fmt.Sprintf("shared by pid %d, the helper; pid %d, test", cmd.Process.Pid, os.Getpid())
	if got := locked.Who(); got != want {
		t.Errorf("the holders are %q, expected %q", got, want)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	l, err = Acquire(path, "exclusive")
	if err != nil {
		t.Fatalf("after the kill: %v", err)
	}
	_ = l.Release()
	// only stale lines: the file does not tell who holds it
	if who := (&LockedError{Path: path, Holder: "shared 2147483646 gone@host\n"}).Who(); who != "" {
		t.Errorf("the holder of the stale line is %q", who)
	}
}

// Many processes that lock the file shared at the same time all get it (the first one empties the file meanwhile)
func TestSharedTogether(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dev.lock")
	const holders = 20
	errs := make(chan error, holders)
	locks := make(chan *Lock, holders)
	for i := 0; i < holders; i++ {
		go func() {
			l, err := AcquireShared(path, fmt.Sprintf("holder %d", i))
			locks <- l
			errs <- err
		}()
	}
	for i := 0; i < holders; i++ {
		if err := <-errs; err != nil {
			t.Errorf("a shared lock failed: %v", err)
		}
		defer (<-locks).Release()
	}
	content, _ := os.ReadFile(path)
	if n := strings.Count(string(content), sharedPrefix); n != holders {
		t.Errorf("the file has %d lines of %d holders:\n%s", n, holders, content)
	}
}
