//go:build windows

package lockfile

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// lockOffset is the offset of the locked byte: far after the content, because a Windows lock forbids reading the
// locked bytes, and the others read who holds the lock
const lockOffset = 0x7fffffff_00000000

func lockedByte() *windows.Overlapped {
	return &windows.Overlapped{Offset: uint32(lockOffset & 0xffffffff), OffsetHigh: uint32(lockOffset >> 32)}
}

// tryLock locks the file exclusively or shared, without waiting. It tells if it is locked. Windows releases the lock
// when the process exits. (Go opens the files without inheritance, so the processes that runtree starts do not get it.)
func tryLock(f *os.File, exclusive bool) (bool, error) {
	var flags uint32 = windows.LOCKFILE_FAIL_IMMEDIATELY
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, lockedByte())
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return false, nil
	}
	return false, err
}

// unlock releases the lock of the open file
func unlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, lockedByte())
}

// appendLine adds a line to the file that was opened for appending. Appending is not atomic everywhere (wine, network
// shares): the writers wait for each other with a lock on another byte.
func appendLine(f *os.File, line string) {
	o := lockedByte()
	o.Offset++
	h := windows.Handle(f.Fd())
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, o); err == nil {
		defer func() { _ = windows.UnlockFileEx(h, 0, 1, 0, o) }()
	}
	_, _ = f.WriteString(line)
}

// stillActive is the exit code of a process that has not exited (STILL_ACTIVE)
const stillActive = 259

// pidAlive tells if a process with this pid runs
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED) // it runs, as another user
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == stillActive
}
