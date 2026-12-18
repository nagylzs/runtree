//go:build !unix && !windows

package lockfile

import (
	"errors"
	"os"
)

var errNotSupported = errors.New("lock files are not supported on this system")

// tryLock is not implemented on the systems that are neither Unix nor Windows
func tryLock(*os.File, bool) (bool, error) {
	return false, errNotSupported
}

func unlock(*os.File) error {
	return errNotSupported
}

func pidAlive(int) bool {
	return false
}

func appendLine(f *os.File, line string) {
	_, _ = f.WriteString(line)
}
