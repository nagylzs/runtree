package rt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nagylzs/runtree/internal/lockfile"
	"github.com/nagylzs/set"
)

// File locks: a name in xlocks or rlocks that starts with FileLockPrefix is a lock file, so that the lock works
// between the runs too (two runtrees that run at the same time), not only inside one run.
//
// Inside the run, the name is like any other lock name (the path is made absolute and clean, so two spellings of a
// file are one lock). The node that holds the name in the run (Tree.xAcquiredBy, Tree.rAcquiredBy) holds the file too,
// with an exclusive flock (Tree.fileLocks): the scheduler locks the files before it starts a node (lockFiles), for all
// the nodes that become running with it, all or nothing. When another process holds a file, the node waits
// (Node.FileWait): the scheduler tries again every fileLockRetry, until lock_timeout. The files are released with the
// locks of the node (releaseLocks). They are on the machine of runtree, not on the runners.

// FileLockPrefix starts the lock names that are lock files
const FileLockPrefix = "file:"

// fileLockRetry is the time between two tries of a node to lock a file that another process holds (there is no event
// when the other process releases it)
var fileLockRetry = 3 * time.Second

// FileWait tells that a node waits for a lock file that another process holds
type FileWait struct {
	Path   string    // the lock file
	Holder string    // who holds it, as the lock file says (e.g. "pid 1234, gandalf@host since ..."), or ""
	Since  time.Time // when the node started to wait
	next   time.Time // the next try
}

// IsFileLock tells if a lock name is a lock file, and returns its path
func IsFileLock(name string) (string, bool) {
	return strings.CutPrefix(name, FileLockPrefix)
}

// fileLockNames makes the paths of the lock files in the lock names (the calculated value of prop: xlocks or rlocks)
// absolute and clean, relative to the directory of the tree file. A lock file cannot be a lock file of the run (it
// would wait for its own run), and its directory has to exist.
func (n *Node) fileLockNames(prop string, names *set.Set[string]) (*set.Set[string], error) {
	var files []string
	for _, name := range names.List() {
		if _, ok := IsFileLock(name); ok {
			files = append(files, name)
		}
	}
	if len(files) == 0 {
		return names, nil
	}
	slices.Sort(files)
	res := names.Clone()
	for _, name := range files {
		path, _ := IsFileLock(name)
		if strings.TrimSpace(path) == "" {
			return nil, propErrorf(prop, "invalid %s: %q has no file (e.g. file:locks/build.lock)", prop, name)
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(n.Tree.dir, path)
		}
		path = filepath.Clean(path)
		for _, runLock := range n.Tree.runLockFiles() {
			if sameFile(path, runLock) {
				return nil, propErrorf(prop, "invalid %s: %s is a lock file of the whole run (lock, shared_lock, "+
					"--lock or --shared-lock), the node would wait for its own run", prop, path)
			}
		}
		if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
			return nil, propErrorf(prop, "invalid %s: the directory of the lock file %s does not exist", prop, path)
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return nil, propErrorf(prop, "invalid %s: the lock file %s is a directory", prop, path)
		}
		res.Remove(name)
		res.Add(FileLockPrefix + path)
	}
	return res, nil
}

// runLockFiles returns the lock files of the whole run: the lock and shared_lock of the root node, and the ones of
// the command line (Sources.RunLocks)
func (t *Tree) runLockFiles() []string {
	files := slices.Clone(t.runLocks)
	if t.Root != nil {
		for _, l := range slices.Concat(t.Root.Lock, t.Root.SharedLock) {
			if !filepath.IsAbs(l) {
				l = filepath.Join(t.dir, l)
			}
			files = append(files, filepath.Clean(l))
		}
	}
	return files
}

// sameFile tells if two clean, absolute paths are the same file (also through links, when the files exist)
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// SetLockHolder sets what the nodes write into their lock files: who runs the tree (e.g. gandalf@host), and the tree
// file
func (t *Tree) SetLockHolder(who string, treeFile string) {
	t.lockWho, t.lockTreeFile = who, treeFile
}

// lockHolder is what the node writes into its lock files (after the pid): who, since when, the tree file and the
// node, like the lock file of the tree (see app.LockTree)
func (n *Node) lockHolder() string {
	who := n.Tree.lockWho
	if who == "" {
		who = "runtree"
	}
	holder := fmt.Sprintf("%s since %s", who, time.Now().Format("2006-01-02 15:04:05 -0700"))
	if n.Tree.lockTreeFile != "" {
		holder += ", tree " + n.Tree.lockTreeFile
	}
	return fmt.Sprintf("%s, node %s (%s)", holder, n.DisplayLabel(), n.Path())
}

// fileLocksOf returns the lock files (names) of the xlocks and rlocks of the node, sorted
func (n *Node) fileLocksOf() []string {
	var names []string
	for _, s := range []*set.Set[string]{n.Calculated.XLocks, n.Calculated.RLocks} {
		if s == nil {
			continue
		}
		for _, name := range s.List() {
			if _, ok := IsFileLock(name); ok {
				names = append(names, name)
			}
		}
	}
	return sorted(names)
}

// HasFileLocks tells if the node has lock files in its xlocks or rlocks
func (n *Node) HasFileLocks() bool {
	return len(n.fileLocksOf()) > 0
}

// fileWaiting tells if the node waits for a lock file, and it is not time to try again
func (n *Node) fileWaiting() bool {
	return n.FileWait != nil && time.Now().Before(n.FileWait.next)
}

// lockFiles locks the lock files that are needed to start n (or to make it running): the ones of n and of the nodes
// above it that do not hold their locks yet (they become running with n), in the order of the tree and of the paths.
// All or nothing: when a file is locked by another process, the files that were locked now are released, and the node
// of that file is returned: it waits (FileWait), or it has failed (its lock_timeout is over, or the file cannot be
// locked at all; its status is updated). It returns nil when all the files are held. It must be called in locked
// state. The files that are not used after all (the nodes did not become running) are released by
// releaseUnusedFileLocks.
func (t *Tree) lockFiles(n *Node) *Node {
	var chain []*Node
	for c := n; c != nil; c = c.Parent {
		chain = append(chain, c)
	}
	slices.Reverse(chain)
	var locked []string
	var waited []*Node
	for _, c := range chain {
		if c.holdsLocks {
			continue // with its files
		}
		for _, name := range c.fileLocksOf() {
			if _, held := t.fileLocks[name]; held {
				continue
			}
			path, _ := IsFileLock(name)
			l, err := lockfile.Acquire(path, c.lockHolder())
			if err != nil {
				for _, name := range locked {
					t.releaseFileLock(name)
				}
				c.fileLockFailed(path, err)
				return c
			}
			t.fileLocks[name] = l
			locked = append(locked, name)
		}
		if c.FileWait != nil {
			waited = append(waited, c)
		}
	}
	for _, c := range waited {
		w := c.FileWait
		c.FileWait = nil
		d := time.Since(w.Since)
		c.log().Info(fmt.Sprintf("locked the file %s after waiting for %s", w.Path, formatDuration(d)), attrEvent,
			EventFileLocked, "file", w.Path, "waited", d.Round(time.Second).Seconds())
	}
	return nil
}

// fileLockFailed is called when the node could not lock a file: it waits (the scheduler tries again later), or it
// fails when its lock_timeout is over (or the file cannot be locked at all)
func (n *Node) fileLockFailed(path string, err error) {
	now := time.Now()
	var lockedErr *lockfile.LockedError
	if !errors.As(err, &lockedErr) {
		// e.g. the file cannot be opened: waiting does not help
		n.failLock(fmt.Sprintf("could not lock the file %s: %s", path, err))
		return
	}
	holder := lockedErr.Who()
	by := "it is locked by another process"
	if holder != "" {
		by = "it is locked, the lock file says: " + holder
	}
	w := n.FileWait
	if w == nil {
		w = &FileWait{Since: now}
	}
	w.Path, w.Holder = path, holder
	if n.LockTimeout >= 0 && now.Sub(w.Since) >= n.LockTimeout {
		msg := fmt.Sprintf("could not lock the file %s in %s (lock_timeout): %s", path, DurationText(n.LockTimeout), by)
		if n.LockTimeout == 0 {
			msg = fmt.Sprintf("could not lock the file %s (lock_timeout is 0, it does not wait): %s", path, by)
		}
		n.failLock(msg)
		return
	}
	w.next = now.Add(fileLockRetry)
	if n.LockTimeout >= 0 {
		if deadline := w.Since.Add(n.LockTimeout); deadline.Before(w.next) {
			w.next = deadline
		}
	}
	if n.FileWait == nil {
		limit := ""
		if n.LockTimeout >= 0 {
			limit = fmt.Sprintf(" (for %s at most)", DurationText(n.LockTimeout))
		}
		n.log().Info(fmt.Sprintf("waiting for the lock file %s%s: %s", path, limit, by), attrEvent, EventFileLockWait,
			"file", path, "holder", holder)
	}
	n.FileWait = w
	n.Blocked = true
	n.SchedulerMessage = fileLockMessage
}

// fileLockMessage is the scheduler message of a node that waits for a lock file
const fileLockMessage = "blocked: file lock"

// failLock makes the node fail because of its lock files (it gets the status of its on_error), and logs why
func (n *Node) failLock(msg string) {
	n.FileWait = nil
	n.LockError = msg
	n.log().Error(msg, attrEvent, EventFileLockFailed)
	if n.Type == TypeRun {
		n.StartError = msg
	}
	n.updateStatusesUp(true)
}

// releaseFileLock releases a lock file that is held (by its lock name)
func (t *Tree) releaseFileLock(name string) {
	if l, ok := t.fileLocks[name]; ok {
		if err := l.Release(); err != nil {
			t.logger.Warn("could not release a lock file", "file", name, "error", err)
		}
		delete(t.fileLocks, name)
	}
}

// releaseUnusedFileLocks releases the lock files that no node holds in the run (e.g. they were locked for a start
// that failed). It must be called in locked state.
func (t *Tree) releaseUnusedFileLocks() {
	for name := range t.fileLocks {
		if _, x := t.xAcquiredBy[name]; x {
			continue
		}
		if _, r := t.rAcquiredBy[name]; r {
			continue
		}
		t.releaseFileLock(name)
	}
}

// lockMissingFile locks a lock file of a node that got the lock in the run without its file (the scheduler and the
// operations lock the files first, see lockFiles): the node runs already, so the failure is only logged
func (n *Node) lockMissingFile(name string) {
	t := n.Tree
	if _, held := t.fileLocks[name]; held {
		return
	}
	path, ok := IsFileLock(name)
	if !ok {
		return
	}
	l, err := lockfile.Acquire(path, n.lockHolder())
	if err != nil {
		n.log().Error(fmt.Sprintf("the node is active without its lock file: %s", err), attrEvent, EventFileLockFailed,
			"file", path)
		return
	}
	t.fileLocks[name] = l
}

// HeldFileLocks returns the paths of the lock files that the tree holds, sorted. It must be called in locked state.
func (t *Tree) HeldFileLocks(locked bool) []string {
	if !locked {
		panic("must be called in locked state")
	}
	paths := make([]string, 0, len(t.fileLocks))
	for name := range t.fileLocks {
		path, _ := IsFileLock(name)
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

// lockFilesNow is lockFiles for an operation, that does not wait: when a file is locked by another process, it
// returns the error, and the nodes are as they were
func (t *Tree) lockFilesNow(n *Node) error {
	var locked []string
	for c := n; c != nil; c = c.Parent {
		if c.holdsLocks {
			continue
		}
		for _, name := range c.fileLocksOf() {
			if _, held := t.fileLocks[name]; held {
				continue
			}
			path, _ := IsFileLock(name)
			l, err := lockfile.Acquire(path, c.lockHolder())
			if err != nil {
				for _, name := range locked {
					t.releaseFileLock(name)
				}
				return err
			}
			t.fileLocks[name] = l
			locked = append(locked, name)
		}
	}
	return nil
}
