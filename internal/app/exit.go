package app

import "github.com/nagylzs/runtree/internal/rt"

// The exit codes with --exit-on-finish, like the ones of runtree-headless
const (
	ExitFailed     = 2 // the root node is Failed
	ExitUnfinished = 3 // runtree was closed before the root node finished
)

// FinishExitCode is the exit code with --exit-on-finish, from the status of the root node when runtree exits
func FinishExitCode(root rt.Status) int {
	switch {
	case !rt.StatusFinished(root):
		return ExitUnfinished
	case rt.StatusHasError(root):
		return ExitFailed
	}
	return 0
}
