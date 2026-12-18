//go:build unix

package lockfile

import (
	"errors"
	"os"
	"syscall"
)

// tryLock locks the file exclusively or shared, without waiting. It tells if it is locked. (The file is opened with
// O_CLOEXEC, so the processes that runtree starts do not inherit the lock.)
func tryLock(f *os.File, exclusive bool) (bool, error) {
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		case errors.Is(err, syscall.EINTR):
			continue
		default:
			return false, err
		}
	}
}

// unlock releases the lock of the open file
func unlock(f *os.File) error {
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// pidAlive tells if a process with this pid runs (also when it is of another user)
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// appendLine adds a line to the file that was opened with O_APPEND: the write is atomic, the lines of several writers
// do not overwrite each other
func appendLine(f *os.File, line string) {
	_, _ = f.WriteString(line)
}
