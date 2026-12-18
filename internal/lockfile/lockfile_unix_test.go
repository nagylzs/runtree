//go:build unix

package lockfile

import (
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// The processes that are started meanwhile do not keep the lock after it is released
func TestNotInherited(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.lock")
	l, err := Acquire(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sleep", "5")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	_ = l.Release()
	l2, err := Acquire(path, "again")
	if err != nil {
		t.Fatalf("the child holds the lock: %v", err)
	}
	_ = l2.Release()
}

// A process that is being started has a copy of the lock file until its exec (the file is close-on-exec): Release
// unlocks the file, so the copy does not keep the lock. The copy is a dup here.
func TestReleasedWithACopyOpen(t *testing.T) {
	for _, shared := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "tree.lock")
		acquire := Acquire
		if shared {
			acquire = AcquireShared
		}
		l, err := acquire(path, "test")
		if err != nil {
			t.Fatal(err)
		}
		fd, err := syscall.Dup(int(l.f.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Release(); err != nil {
			t.Errorf("shared %v: %v", shared, err)
		}
		l2, err := Acquire(path, "again")
		if err != nil {
			t.Errorf("shared %v: the copy of the file holds the lock: %v", shared, err)
		}
		_ = l2.Release()
		_ = syscall.Close(fd)
	}
}
