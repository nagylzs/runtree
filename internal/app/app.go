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

	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/lockfile"
	"github.com/nagylzs/runtree/internal/logdb"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/runtree/internal/version"
)

// ExitLocked is the exit code when the lock file is locked by another runtree (EX_TEMPFAIL: try again later)
const ExitLocked = 75

// LoadTree loads a tree file for a run (fileArg is the file as it was given), with the options of the command line:
// --runner, --max-depth, the variables of --var and --vars-file, and the lock files (a node cannot have them as its
// lock files). The warnings are printed to stderr, and returned too.
func LoadTree(fileArg string, args config.RunArgs) (*rt.Tree, string, rt.ParseErrors, error) {
	fullFilePath, err := filepath.Abs(fileArg)
	if err != nil {
		return nil, "", nil, fmt.Errorf("could open input file %v: %w", fileArg, err)
	}
	sources := rt.NewSources()
	sources.DefaultRunner = args.Runner
	for _, l := range []string{args.Lock, args.SharedLock} {
		if l != "" {
			sources.RunLocks = append(sources.RunLocks, l)
		}
	}
	if sources.VarsFiles, err = loadVarsFiles(args.VarsFile); err != nil {
		return nil, fullFilePath, nil, err
	}
	if sources.Vars, err = parseVarOptions(args.Var); err != nil {
		return nil, fullFilePath, nil, err
	}
	sources.WarnUnusedVars = args.Check
	_, filename, err := rt.AddTree(fullFilePath, sources)
	if err != nil {
		return nil, fullFilePath, nil, err
	}
	tree, err := rt.ParseToDom(sources, filename, args.MaxDepth)
	if tree != nil {
		userName, host := CurrentUser()
		tree.SetLockHolder(userName+"@"+host, fullFilePath)
	}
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

// LockTree acquires the lock files of the run of the tree: the one of --lock (when it is given) and the ones of the
// lock property of the root node (relative to the tree file) exclusively, the ones of --shared-lock and of the
// shared_lock property shared. It locks all of them, or none: when one is locked by another process, it releases the
// others, and returns the *lockfile.LockedError of that file. It returns a function that releases them.
func LockTree(args config.RunArgs, tree *rt.Tree, treeFile string) (func(), error) {
	type lockPath struct {
		path   string
		shared bool
	}
	var paths []lockPath
	add := func(option string, property []string, shared bool) {
		if option != "" {
			paths = append(paths, lockPath{option, shared})
		}
		for _, l := range property {
			if !filepath.IsAbs(l) {
				l = filepath.Join(filepath.Dir(treeFile), l)
			}
			paths = append(paths, lockPath{l, shared})
		}
	}
	// the exclusive ones first: a file that is in both is locked exclusively
	add(args.Lock, tree.Root.Lock, false)
	add(args.SharedLock, tree.Root.SharedLock, true)
	// Always in the same order: if two trees with common files start at the same time, and lock them in a different
	// order, then both could fail because of the other one.
	slices.SortStableFunc(paths, func(a, b lockPath) int { return strings.Compare(realPath(a.path), realPath(b.path)) })
	userName, host := CurrentUser()
	holder := fmt.Sprintf("%s@%s since %s, tree %s", userName, host, time.Now().Format("2006-01-02 15:04:05 -0700"),
		treeFile)
	type heldLock struct {
		lock   *lockfile.Lock
		info   os.FileInfo
		shared bool
	}
	var held []heldLock
	release := func() {
		for i := len(held) - 1; i >= 0; i-- {
			_ = held[i].lock.Release()
		}
	}
	acquire := func(p lockPath) (*lockfile.Lock, error) {
		if p.shared {
			return lockfile.AcquireShared(p.path, holder)
		}
		return lockfile.Acquire(p.path, holder)
	}
	for _, p := range paths {
		// The same file is locked once: runtree would find it locked by itself. The files are compared, not the paths,
		// because of the links and the file systems that ignore the case. (A file that does not exist is not held.)
		same := -1
		if info, err := os.Stat(p.path); err == nil {
			same = slices.IndexFunc(held, func(h heldLock) bool { return h.info != nil && os.SameFile(h.info, info) })
		}
		if same >= 0 && (p.shared || !held[same].shared) {
			continue
		}
		if same >= 0 {
			// it is held shared, under another name: exclusively instead
			_ = held[same].lock.Release()
			held = slices.Delete(held, same, same+1)
		}
		l, err := acquire(p)
		if err != nil {
			release()
			return nil, err
		}
		h := heldLock{lock: l, shared: p.shared}
		if info, err := os.Stat(p.path); err == nil {
			h.info = info
		}
		held = append(held, h)
		how := "holding the lock"
		if p.shared {
			how = "holding the shared lock"
		}
		slog.Info(how, "file", p.path)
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
	// the variables that the run was started with (--var, --vars-file), and the files they are from
	var vars logdb.RunVars
	for _, v := range tree.CommandLineVars() {
		if vars.Vars == nil {
			vars.Vars = make(map[string]any)
		}
		vars.Vars[v.Name] = v.Value
		if file, ok := strings.CutPrefix(v.Source, rt.VarSourceFile+" "); ok && !slices.Contains(vars.Files, file) {
			vars.Files = append(vars.Files, file)
		}
	}
	slices.Sort(vars.Files)
	db, err := logdb.Open(path, logdb.RunInfo{TreeFile: treeFile, Host: host, User: userName, Pid: os.Getpid(),
		Version: version.LocalVersion(), Vars: vars})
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
