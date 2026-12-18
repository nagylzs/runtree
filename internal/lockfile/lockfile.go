// Package lockfile is a lock on a file, so that a tree (runtree --lock) or a step of it (a "file:" lock of a node) is
// not run twice at the same time. A lock is exclusive, or shared: any number of processes can hold a file shared, and
// nobody can lock it exclusively meanwhile (--shared-lock).
//
// It is a flock(2) lock: the kernel releases it when the process exits in any way (also when it is killed), so there
// are no stale locks, and it is atomic. The file is never deleted (deleting it would let two processes lock two
// different files with the same name). While an exclusive lock is held, the file has the pid of the holder on its
// first line (like a pid file), and who holds it on the second one. The shared holders have a line each, see
// AcquireShared.
package lockfile

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Lock is a held lock, it is released by Release or when the process exits
type Lock struct {
	f *os.File
}

// LockedError is the error of Acquire and AcquireShared when another process holds the lock
type LockedError struct {
	Path   string
	Holder string // the content of the file: the pid and who holds the lock, as the holders wrote it
}

func (e *LockedError) Error() string {
	// a holder that cannot write the file leaves the content of an earlier holder there
	who := e.Who()
	if who == "" {
		return fmt.Sprintf("%s is locked by another process", e.Path)
	}
	return fmt.Sprintf("%s is locked, the lock file says: %s", e.Path, who)
}

// Who tells who holds the lock, as the lock file says: "pid 1234, gandalf@host since ..., tree ..." for an exclusive
// holder, or "shared by pid 1234, ...; pid 1240, ..." for the shared holders that still run. It is "" when the file
// does not tell it.
func (e *LockedError) Who() string {
	content := strings.TrimSpace(e.Holder)
	if shared := sharedHolders(content); shared != nil {
		if len(shared) == 0 {
			return ""
		}
		return "shared by " + strings.Join(shared, "; ")
	}
	pid, who, _ := strings.Cut(content, "\n")
	who, _, _ = strings.Cut(strings.TrimSpace(who), "\n")
	switch {
	case pid == "":
		return ""
	case who == "":
		return "pid " + pid
	}
	return fmt.Sprintf("pid %s, %s", pid, who)
}

// sharedPrefix starts the line of a shared holder in the lock file
const sharedPrefix = "shared "

// sharedHolders returns the shared holders of the content of a lock file that still run ("pid N, who"), or nil when
// the content is not the one of shared holders
func sharedHolders(content string) []string {
	if !strings.HasPrefix(content, sharedPrefix) {
		return nil
	}
	holders := []string{}
	for _, line := range strings.Split(content, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), sharedPrefix)
		if !ok {
			continue
		}
		pidText, who, _ := strings.Cut(rest, " ")
		pid, err := strconv.Atoi(pidText)
		// the line of a holder that exited (its lock is released by the kernel) stays until the file is free
		if err != nil || !pidAlive(pid) {
			continue
		}
		if who = strings.TrimSpace(who); who == "" {
			holders = append(holders, "pid "+pidText)
		} else {
			holders = append(holders, fmt.Sprintf("pid %s, %s", pidText, who))
		}
	}
	return holders
}

// open opens the lock file (it creates it when needed), and tells if it can be written. Any user who can open the
// file can lock it, also when it can only be read (then the holder is not written).
func open(path string, flag int) (*os.File, bool, error) {
	f, err := os.OpenFile(path, flag|os.O_RDWR|os.O_CREATE, 0666)
	if errors.Is(err, os.ErrPermission) {
		f, err = os.Open(path)
		return f, false, err
	}
	return f, true, err
}

// Acquire locks the file at path exclusively (it creates it when needed), and writes the pid of the process and holder
// into it (when the file is writable). It returns a *LockedError when another process holds the lock, exclusively or
// shared.
func Acquire(path string, holder string) (*Lock, error) {
	f, writable, err := open(path, 0)
	if err != nil {
		return nil, err
	}
	locked, err := tryLock(f, true)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("could not lock %s: %w", path, err)
	}
	if !locked {
		return nil, lockedError(f, path)
	}
	if writable {
		content := fmt.Sprintf("%d\n%s\n", os.Getpid(), oneLine(holder))
		if err := f.Truncate(0); err == nil {
			_, _ = f.WriteAt([]byte(content), 0)
		}
	}
	return &Lock{f: f}, nil
}

// sharedTries and sharedRetry: a shared lock is tried again for a moment when the file is locked, because the first
// shared holder locks the file exclusively while it empties it (see AcquireShared)
const sharedTries = 10
const sharedRetry = 10 * time.Millisecond

// AcquireShared locks the file at path shared (it creates it when needed): other processes can lock it shared too, but
// not exclusively. It returns a *LockedError when another process holds the lock exclusively.
//
// The shared holders do not rewrite the file, there can be several of them: each one appends a line with its pid and
// holder (when the file is writable). The line of a holder that exited is ignored (see LockedError.Who), and the lines
// are removed by the next holder that finds the file free: it locks the file exclusively for a moment, and empties
// it. Release does not remove the line (the others hold the file), so it is only right while the process runs.
func AcquireShared(path string, holder string) (*Lock, error) {
	f, writable, err := open(path, os.O_APPEND)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Lock, error) {
		_ = f.Close()
		return nil, fmt.Errorf("could not lock %s: %w", path, err)
	}
	// Nobody holds it: the content is of earlier holders, it is removed. Only a process that holds the file exclusively
	// empties it, and the holders write their lines while they hold it shared, so no line of a holder is lost.
	alone, err := tryLock(f, true)
	if err != nil {
		return fail(err)
	}
	if alone {
		if writable {
			// by its path: on Windows, a file that is opened for appending cannot be truncated
			_ = os.Truncate(path, 0)
		}
		// not atomic: another process can lock it meanwhile, then this one is like any other shared holder
		if err := unlock(f); err != nil {
			return fail(err)
		}
	}
	for try := 1; ; try++ {
		locked, err := tryLock(f, false)
		if err != nil {
			return fail(err)
		}
		if locked {
			break
		}
		if try == sharedTries {
			return nil, lockedError(f, path)
		}
		time.Sleep(sharedRetry)
	}
	if writable {
		// the lines of the holders do not overwrite each other
		appendLine(f, fmt.Sprintf("%s%d %s\n", sharedPrefix, os.Getpid(), oneLine(holder)))
	}
	return &Lock{f: f}, nil
}

// lockedError closes the file that could not be locked, and returns its *LockedError
func lockedError(f *os.File, path string) error {
	content, _ := os.ReadFile(path)
	_ = f.Close()
	return &LockedError{Path: path, Holder: string(content)}
}

// oneLine keeps the holder in one line of the lock file
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(s)), " ")
}

// Release releases the lock (the file stays)
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	// Closing the file is not enough: a process that is being started at this moment has a copy of the file between
	// its fork and its exec, and the lock would stay until that copy is closed.
	_ = unlock(l.f)
	err := l.f.Close()
	l.f = nil
	return err
}
