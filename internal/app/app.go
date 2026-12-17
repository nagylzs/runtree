// Package app is what runtree (the GUI) and runtree-headless share: loading the tree for a run, the lock file, the log
// database, and stopping the processes when they exit.
package app

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nagylzs/runtree/internal/lockfile"
	"github.com/nagylzs/runtree/internal/logdb"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/runtree/internal/version"
)

// ExitLocked is the exit code when the lock file is locked by another runtree (EX_TEMPFAIL: try again later)
const ExitLocked = 75

// LoadTree loads a tree file for a run (fileArg is the file as it was given). The warnings are printed to stderr, and
// returned too. maxDepth is the --max-depth option, defaultRunner is --runner.
func LoadTree(fileArg string, defaultRunner string, maxDepth uint) (*rt.Tree, string, rt.ParseErrors, error) {
	fullFilePath, err := filepath.Abs(fileArg)
	if err != nil {
		return nil, "", nil, fmt.Errorf("could open input file %v: %w", fileArg, err)
	}
	sources := rt.NewSources()
	sources.DefaultRunner = defaultRunner
	_, filename, err := rt.AddTree(fullFilePath, sources)
	if err != nil {
		return nil, fullFilePath, nil, err
	}
	tree, err := rt.ParseToDom(sources, filename, maxDepth)
	// the warnings are printed before the errors (see PrintLoadError)
	warnings := sources.Warnings()
	if len(warnings) > 0 {
		_, _ = fmt.Fprintln(os.Stderr, warnings.Error())
	}
	return tree, fullFilePath, warnings, err
}

// PrintCheck prints the result of --check: the tree file (as it was given) is OK, with the numbers of the nodes and
// the warnings
func PrintCheck(fileArg string, tree *rt.Tree, warnings rt.ParseErrors) {
	_, _ = fmt.Fprintf(os.Stderr, "%s: OK%s%s\n", fileArg, plural(", %d node", len(tree.Nodes)),
		plural(", %d warning", len(warnings)))
}

// plural formats a count with format (e.g. ", %d warning"), with an "s" if count > 1. It is empty when count is 0.
func plural(format string, count int) string {
	if count == 0 {
		return ""
	}
	res := fmt.Sprintf(format, count)
	if count > 1 {
		res += "s"
	}
	return res
}

// PrintLoadError prints the errors of loading the tree (rt.ParseErrors, *rt.ParseError) and of its lock file
// (*lockfile.LockedError) to stderr, and returns the exit code: 1, or ExitLocked. It returns 0 for other errors, and
// does not print them.
func PrintLoadError(err error) int {
	var parseErrs rt.ParseErrors
	var parseErr *rt.ParseError
	var lockedErr *lockfile.LockedError
	switch {
	case errors.As(err, &parseErrs):
		// file:line:col: message lines, and their details on separate lines
		_, _ = fmt.Fprintln(os.Stderr, parseErrs.Error())
		if len(parseErrs) > 1 {
			_, _ = fmt.Fprintf(os.Stderr, "%d errors\n", len(parseErrs))
		}
		return 1
	case errors.As(err, &lockedErr):
		_, _ = fmt.Fprintln(os.Stderr, "the tree cannot be run now: "+lockedErr.Error())
		return ExitLocked
	case errors.As(err, &parseErr):
		_, _ = fmt.Fprintln(os.Stderr, parseErr.Error())
		return 1
	}
	return 0
}

// LockTree acquires the lock files of the run of the tree: the one of --lock (path, when it is not empty), and the ones
// of the lock property of the root node (relative to the tree file). It locks all of them, or none: when one is locked
// by another process, it releases the others, and returns the *lockfile.LockedError of that file. It returns a function
// that releases them.
func LockTree(path string, tree *rt.Tree, treeFile string) (func(), error) {
	var paths []string
	if path != "" {
		paths = append(paths, path)
	}
	for _, l := range tree.Root.Lock {
		if !filepath.IsAbs(l) {
			l = filepath.Join(filepath.Dir(treeFile), l)
		}
		paths = append(paths, l)
	}
	// Always in the same order: if two trees with common files start at the same time, and lock them in a different
	// order, then both could fail because of the other one.
	slices.SortStableFunc(paths, func(a, b string) int { return strings.Compare(realPath(a), realPath(b)) })

	userName, host := CurrentUser()
	holder := fmt.Sprintf("%s@%s since %s, tree %s", userName, host, time.Now().Format("2006-01-02 15:04:05 -0700"),
		treeFile)
	var locks []*lockfile.Lock
	var held []os.FileInfo
	release := func() {
		for i := len(locks) - 1; i >= 0; i-- {
			_ = locks[i].Release()
		}
	}
	for _, p := range paths {
		// The same file is locked once: runtree would find it locked by itself. The files are compared, not the paths,
		// because of the links and the file systems that ignore the case. (A file that does not exist is not held.)
		if info, err := os.Stat(p); err == nil &&
			slices.ContainsFunc(held, func(h os.FileInfo) bool { return os.SameFile(h, info) }) {
			continue
		}
		l, err := lockfile.Acquire(p, holder)
		if err != nil {
			release()
			return nil, err
		}
		locks = append(locks, l)
		if info, err := os.Stat(p); err == nil {
			held = append(held, info)
		}
		slog.Info("holding the lock", "file", p)
	}
	return release, nil
}

// realPath returns the absolute path of a file without symbolic links. The file may not exist yet.
func realPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path))
	}
	return path
}

// runUser is the name of the person who runs the tree (--user), or "" for the name of the user
var runUser string

// SetUser sets the name of the person who runs the tree (--user), for the lock file and the log database. An empty name
// is the same as none. It is for a common account (e.g. root); nothing checks who it is.
func SetUser(name string) error {
	name = strings.TrimSpace(name)
	// it is in one line of the lock file and of the table of --show-runs
	if i := strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }); i >= 0 || !utf8.ValidString(name) {
		return fmt.Errorf("invalid name: %q (it must be one line of printable characters)", name)
	}
	runUser = name
	return nil
}

// CurrentUser returns the name of the user (or the one of SetUser) and the host
func CurrentUser() (string, string) {
	host, _ := os.Hostname()
	if runUser != "" {
		return runUser, host
	}
	name := ""
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return name, host
}

// OpenLogDB starts a run in the log database (--log-db), with the nodes of the tree. The caller makes the tree save
// its events (DB.Handler) and its terminal output (LogDBRecorder) there.
func OpenLogDB(path string, treeFile string, tree *rt.Tree) (*logdb.DB, error) {
	userName, host := CurrentUser()
	db, err := logdb.Open(path, logdb.RunInfo{TreeFile: treeFile, Host: host, User: userName, Pid: os.Getpid(),
		Version: version.LocalVersion()})
	if err != nil {
		return nil, err
	}
	var nodes []logdb.NodeInfo
	var walk func(n *rt.Node)
	walk = func(n *rt.Node) {
		parent := ""
		if n.Parent != nil {
			parent = n.Parent.Id
		}
		nodes = append(nodes, logdb.NodeInfo{ID: n.Id, ParentID: parent, Type: rt.TypeName(n.Type),
			Label: n.DisplayLabel(), Path: n.Path()})
		for _, c := range n.Nodes {
			walk(c)
		}
	}
	walk(tree.Root)
	if err := db.AddNodes(nodes); err != nil {
		_ = db.Close()
		return nil, err
	}
	slog.Info("saving the log", "file", path, "run", db.RunID())
	return db, nil
}

// CloseLogDB closes the log database, it logs the error
func CloseLogDB(db *logdb.DB) {
	if err := db.Close(); err != nil {
		slog.Error("could not close the log database", "error", err)
	}
}

// LogDBRecorder saves the terminal output of the nodes in the log database
func LogDBRecorder(db *logdb.DB) rt.OutputRecorder {
	return logDBRecorder{db}
}

type logDBRecorder struct {
	db *logdb.DB
}

func (r logDBRecorder) NodeOutput(n *rt.Node, start int) io.Writer {
	return r.db.Output(n.Id, start)
}

// StopRunning stops the scheduler, and terminates the running processes when runtree exits, so that they do not
// outlive runtree: the local runner terminates its own ones (as rtrunner does when runtree disconnects), the ones on
// ssh and TCP runners get the signals through their connections. It waits until they exit, and their exit is logged.
func StopRunning(tree *rt.Tree) {
	tree.StopScheduler()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if n := runner.LocalProcesses(); n > 0 {
			slog.Warn("terminating the processes of the local runner", "processes", n)
		}
		if !runner.StopLocal(runner.StopLocalTimeout) {
			slog.Error("some processes of the local runner did not exit", "processes", runner.LocalProcesses())
		}
	}()
	go func() {
		defer wg.Done()
		tree.TerminateRemote(runner.StopLocalTimeout)
	}()
	wg.Wait()
}
