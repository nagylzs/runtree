package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/lockfile"
	"github.com/nagylzs/runtree/internal/logdb"
	"github.com/nagylzs/runtree/internal/rt"
)

// locked tells if another process could not lock the file now (a lock of the same process works like another's:
// flock locks the opened file)
func locked(t *testing.T, path string) bool {
	t.Helper()
	l, err := lockfile.Acquire(path, "the test")
	var lockedErr *lockfile.LockedError
	if errors.As(err, &lockedErr) {
		return true
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Release()
	return false
}

// LockTree locks the file of --lock and the lock of the root node (relative to the tree file), the same file once.
// When one of them is locked, the other one is released.
func TestLockTree(t *testing.T) {
	dir := t.TempDir()
	treeFile := filepath.Join(dir, "tree.rt.yaml")
	if err := os.WriteFile(treeFile, []byte("tree:\n  lock: tree.lock\n  args: [\"true\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tree, _, _, err := LoadTree(treeFile, config.RunArgs{MaxDepth: config.DefaultMaxDepth})
	if err != nil {
		t.Fatal(err)
	}
	treeLock, other := filepath.Join(dir, "tree.lock"), filepath.Join(dir, "other.lock")

	release, err := LockTree(config.RunArgs{Lock: other}, tree, treeFile)
	if err != nil {
		t.Fatal(err)
	}
	if !locked(t, other) || !locked(t, treeLock) {
		t.Error("the files are not locked")
	}
	release()
	if locked(t, other) || locked(t, treeLock) {
		t.Error("the files are not released")
	}

	release, err = LockTree(config.RunArgs{Lock: treeLock}, tree, treeFile) // the same file twice
	if err != nil {
		t.Fatal(err)
	}
	release()

	held, err := lockfile.Acquire(treeLock, "someone")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	var lockedErr *lockfile.LockedError
	if _, err := LockTree(config.RunArgs{Lock: other}, tree, treeFile); !errors.As(err, &lockedErr) {
		t.Errorf("the error is %v", err)
	}
	if locked(t, other) {
		t.Error("the lock of --lock is not released")
	}
}

// lockTestTree loads a tree with the value of the lock property, from a file in dir
func lockTestTree(t *testing.T, dir, value string) (*rt.Tree, string) {
	t.Helper()
	treeFile := filepath.Join(dir, "tree.rt.yaml")
	if err := os.WriteFile(treeFile, []byte("tree:\n  lock: "+value+"\n  args: [\"true\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tree, _, _, err := LoadTree(treeFile, config.RunArgs{MaxDepth: config.DefaultMaxDepth})
	if err != nil {
		t.Fatal(err)
	}
	return tree, treeFile
}

// A list of lock files: all of them are locked, or none
func TestLockTreeList(t *testing.T) {
	dir := t.TempDir()
	tree, treeFile := lockTestTree(t, dir, "[c.lock, a.lock, ./b.lock, a.lock]")
	var files []string
	for _, name := range []string{"a.lock", "b.lock", "c.lock"} {
		files = append(files, filepath.Join(dir, name))
	}
	for _, option := range []string{"", files[1]} { // --lock is one of them too
		release, err := LockTree(config.RunArgs{Lock: option}, tree, treeFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !locked(t, f) {
				t.Errorf("%s is not locked", f)
			}
			content, _ := os.ReadFile(f)
			if pid, who, _ := strings.Cut(string(content), "\n"); pid != strconv.Itoa(os.Getpid()) ||
				!strings.Contains(who, " since ") || !strings.HasSuffix(who, ", tree "+treeFile+"\n") {
				t.Errorf("the content of %s is %q", f, content)
			}
		}
		release()
		for _, f := range files {
			if locked(t, f) {
				t.Errorf("%s is not released", f)
			}
		}
	}

	for _, busy := range files {
		held, err := lockfile.Acquire(busy, "someone")
		if err != nil {
			t.Fatal(err)
		}
		_, err = LockTree(config.RunArgs{}, tree, treeFile)
		var lockedErr *lockfile.LockedError
		if !errors.As(err, &lockedErr) || lockedErr.Path != busy || !strings.Contains(err.Error(), "someone") {
			t.Errorf("%s is held, the error is %v", busy, err)
		}
		for _, f := range files {
			if f != busy && locked(t, f) {
				t.Errorf("%s is held, %s is not released", busy, f)
			}
		}
		_ = held.Release()
	}
}

// The files are locked in the order of their paths, not in the order of the list: when several are held, the error is
// about the first one
func TestLockTreeOrder(t *testing.T) {
	dir := t.TempDir()
	first, last := filepath.Join(dir, "a.lock"), filepath.Join(dir, "z.lock")
	for _, f := range []string{first, last} {
		held, err := lockfile.Acquire(f, "someone")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = held.Release() }()
	}
	for _, value := range []string{"[a.lock, z.lock]", "[z.lock, a.lock]"} {
		tree, treeFile := lockTestTree(t, dir, value)
		_, err := LockTree(config.RunArgs{}, tree, treeFile)
		var lockedErr *lockfile.LockedError
		if !errors.As(err, &lockedErr) || lockedErr.Path != first {
			t.Errorf("lock: %s: the error is %v", value, err)
		}
	}
	// --lock has no priority either
	tree, treeFile := lockTestTree(t, dir, "a.lock")
	var lockedErr *lockfile.LockedError
	if _, err := LockTree(config.RunArgs{Lock: last}, tree, treeFile); !errors.As(err, &lockedErr) || lockedErr.Path != first {
		t.Errorf("with --lock: the error is %v", err)
	}
}

// A file with two names (links) is locked once, runtree does not lock itself out
func TestLockTreeLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "real"), 0700); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"dir": "real", "file.lock": filepath.Join("real", "x.lock")} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	items := []string{"dir/x.lock", "real/x.lock", "file.lock"}
	for range 2 { // the file does not exist at first
		for range items {
			items = slices.Concat(items[1:], items[:1])
			tree, treeFile := lockTestTree(t, dir, "["+strings.Join(items, ", ")+"]")
			release, err := LockTree(config.RunArgs{}, tree, treeFile)
			if err != nil {
				t.Fatalf("%v: %v", items, err)
			}
			if !locked(t, filepath.Join(dir, "real", "x.lock")) {
				t.Errorf("%v: not locked", items)
			}
			release()
		}
	}
}

// The name of SetUser is in the lock file and in the log database instead of the name of the user
func TestSetUser(t *testing.T) {
	t.Cleanup(func() { _ = SetUser("") })
	account, host := CurrentUser()
	dir := t.TempDir()
	tree, treeFile := lockTestTree(t, dir, "tree.lock")
	for i, tc := range []struct{ set, want string }{{"", account}, {"Alice Ödön", "Alice Ödön"}, {" bob ", "bob"}, {" ", account}} {
		if err := SetUser(tc.set); err != nil {
			t.Fatal(err)
		}
		release, err := LockTree(config.RunArgs{}, tree, treeFile)
		if err != nil {
			t.Fatal(err)
		}
		_, err = lockfile.Acquire(filepath.Join(dir, "tree.lock"), "other")
		release()
		if want := ", " + tc.want + "@" + host + " since "; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: the lock error is %v, want %q", tc.set, err, want)
		}
		path := filepath.Join(dir, strconv.Itoa(i)+".db")
		db, err := OpenLogDB(path, treeFile, tree)
		if err != nil {
			t.Fatal(err)
		}
		CloseLogDB(db)
		r, err := logdb.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := r.Runs()
		_ = r.Close()
		if err != nil || len(runs) != 1 || runs[0].User != tc.want || runs[0].Host != host {
			t.Errorf("%q: the runs are %+v, %v", tc.set, runs, err)
		}
	}
	for _, name := range []string{"a\nb", "a\tb", "a\x1b[31m", "a\xff"} {
		if err := SetUser(name); err == nil {
			t.Errorf("%q is accepted", name)
		}
	}
}

// The runs with a shared lock on a file run at the same time, a run with an exclusive lock on it and they exclude each
// other
func TestLockTreeShared(t *testing.T) {
	dir := t.TempDir()
	load := func(name, source string) (*rt.Tree, string) {
		t.Helper()
		treeFile := filepath.Join(dir, name)
		if err := os.WriteFile(treeFile, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		tree, _, _, err := LoadTree(treeFile, config.RunArgs{MaxDepth: config.DefaultMaxDepth})
		if err != nil {
			t.Fatal(err)
		}
		return tree, treeFile
	}
	small, smallFile := load("small.rt.yaml", "tree:\n  shared_lock: dev.lock\n  args: [\"true\"]\n")
	plain, plainFile := load("plain.rt.yaml", "tree:\n  args: [\"true\"]\n")
	big, bigFile := load("big.rt.yaml", "tree:\n  lock: [dev.lock]\n  args: [\"true\"]\n")
	devLock := filepath.Join(dir, "dev.lock")

	first, err := LockTree(config.RunArgs{}, small, smallFile)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LockTree(config.RunArgs{SharedLock: devLock}, plain, plainFile) // --shared-lock
	if err != nil {
		t.Fatalf("the second shared lock: %v", err)
	}
	var lockedErr *lockfile.LockedError
	_, err = LockTree(config.RunArgs{}, big, bigFile)
	if !errors.As(err, &lockedErr) || !strings.Contains(err.Error(), "shared by pid ") ||
		!strings.Contains(err.Error(), ", tree "+smallFile+"; pid ") || !strings.HasSuffix(err.Error(), ", tree "+plainFile) {
		t.Fatalf("the error of the big tree is %v", err)
	}
	if code := PrintLoadError(err); code != ExitLocked {
		t.Errorf("the exit code is %d", code)
	}
	first()
	if _, err = LockTree(config.RunArgs{}, big, bigFile); !errors.As(err, &lockedErr) {
		t.Fatalf("the big tree runs with a small one: %v", err)
	}
	second()
	release, err := LockTree(config.RunArgs{}, big, bigFile)
	if err != nil {
		t.Fatalf("after the small ones: %v", err)
	}
	// the small trees do not start while the big one runs
	_, err = LockTree(config.RunArgs{}, small, smallFile)
	if !errors.As(err, &lockedErr) || !strings.Contains(err.Error(), ", tree "+bigFile) {
		t.Errorf("the error of the small tree is %v", err)
	}
	release()

	// a file that is both: it is locked exclusively, whatever its names are
	if runtime.GOOS != "windows" {
		if err := os.Symlink("dev.lock", filepath.Join(dir, "link.lock")); err != nil {
			t.Fatal(err)
		}
		for _, source := range []string{"tree:\n  shared_lock: [dev.lock, a.lock]\n  lock: link.lock\n  args: [\"true\"]\n",
			"tree:\n  shared_lock: link.lock\n  lock: dev.lock\n  args: [\"true\"]\n"} {
			both, bothFile := load("both.rt.yaml", source)
			release, err := LockTree(config.RunArgs{}, both, bothFile)
			if err != nil {
				t.Fatalf("%s: %v", source, err)
			}
			if l, err := lockfile.AcquireShared(devLock, "test"); err == nil {
				_ = l.Release()
				t.Errorf("%s: the file is only locked shared", source)
			}
			release()
		}
	}
}
