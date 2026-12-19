package nodeview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/set"
)

// The properties of a node are shown in one narrow column of names and values, in the order of what is looked for
// first: the result, the command and where it runs, the times, the settings that differ from the default, the
// dependencies and locks. "Show all" adds the details (the default settings, the raw values).

// Property is a row of the properties
type Property struct {
	ID      string
	Name    string
	Tooltip string
	Copy    bool // it has a copy button (long values)
	Detail  bool // only shown with Show all
}

// Properties are the rows of the properties, in their order
var Properties = []Property{
	{ID: "result", Name: "Result", Tooltip: "The exit code of the process, or why it could not be started"},
	{ID: "progress", Name: "Progress", Tooltip: "The run nodes below this node"},
	{ID: "command", Name: "Command", Tooltip: "The command line of the process (quoted for a shell)", Copy: true},
	{ID: "runner", Name: "Runner", Tooltip: "Where the process runs", Copy: true},
	{ID: "cwd", Name: "Folder", Tooltip: "The working directory of the process (cwd)", Copy: true},
	{ID: "time", Name: "Time", Tooltip: "When it started and finished, and how long it ran"},
	{ID: "pid", Name: "PID", Tooltip: "The process id on the runner"},
	{ID: "settings", Name: "Settings", Tooltip: "The settings of the node that differ from the default"},
	{ID: "provides", Name: "Provides", Tooltip: "The resources that this node provides when it succeeds"},
	{ID: "requires", Name: "Requires", Tooltip: "The resources that this node needs before it starts"},
	{ID: "missing", Name: "Waiting for", Tooltip: "The required resources that are not provided yet"},
	{ID: "locks", Name: "Locks", Tooltip: "The locks that this node holds while it runs"},
	{ID: "blocked", Name: "Blocked by", Tooltip: "The locks that other nodes hold, and the lock file that another " +
		"runtree holds: this node waits for them", Copy: true},

	{ID: "started", Name: "Started", Detail: true},
	{ID: "finished", Name: "Finished", Detail: true},
	{ID: "elapsed", Name: "Elapsed", Tooltip: "The time in running state", Detail: true},
	{ID: "proctime", Name: "Process time", Tooltip: "The sum of the running times of the processes below",
		Detail: true},
	{ID: "speedup", Name: "Speedup", Tooltip: "Process time / elapsed time", Detail: true},
	{ID: "processes", Name: "Processes", Tooltip: "The running processes below, and their limit (max_proc)",
		Detail: true},
	{ID: "on_error", Name: "On error", Tooltip: "on_error: the status when it fails, and the operation on its siblings",
		Detail: true},
	{ID: "children_on_error", Name: "Children on error", Tooltip: "children_on_error: the on_error of the sub-nodes",
		Detail: true},
	{ID: "success_exit_codes", Name: "Success codes", Tooltip: "success_exit_codes: the exit codes that mean success",
		Detail: true},
	{ID: "timeout", Name: "Timeout", Tooltip: "timeout: the longest time that it may run", Detail: true},
	{ID: "lock_timeout", Name: "Lock timeout", Tooltip: "lock_timeout: the longest time that it waits for its lock " +
		"files, while another runtree holds them", Detail: true},
	{ID: "scheduler", Name: "Scheduler", Tooltip: "Why the scheduler does not start it, or that it is finished",
		Detail: true},
}

// PropertyValue is the value of a property for a node; State is "", "success", "failed" or "waiting"
type PropertyValue struct {
	Text, State string
}

// Visible tells if a property is shown for a value: always with Show all (showAll), except the settings, that are in
// their own rows then
func (p Property) Visible(v PropertyValue, showAll bool) bool {
	visible := v.Text != "" && (showAll || !p.Detail)
	switch p.ID {
	case "settings":
		return visible && !showAll
	case "runner":
		return visible && (showAll || v.Text != runner.LocalAddress)
	}
	return visible
}

// PropertyValues returns the values of the properties of a node (see Properties); the empty ones are not shown. It
// must be called with the tree locked.
func PropertyValues(node *rt.Node, now time.Time) map[string]PropertyValue {
	v := make(map[string]PropertyValue, len(Properties))
	set := func(id, text, state string) {
		v[id] = PropertyValue{text, state}
	}
	isRun := node.Type == rt.TypeRun
	elapsed, procTime := node.CalcElapsed()

	if isRun {
		var ps runner.ProcState
		if node.Client != nil {
			ps = node.Client.LastState()
		}
		text, state := resultText(node.StartError, ps, node.Client != nil, node.ExitedSuccessfully(ps),
			node.TimedOut, node.Timeout)
		set("result", text, state)
		command := buildCommandLine(node.Calculated.Args)
		if node.RunnerOnWindows(true) {
			command = rt.WindowsCommandLine(node.Calculated.Args)
		}
		set("command", command, "")
		if ps.Pid != 0 {
			if ps.Alive() {
				set("pid", strconv.Itoa(ps.Pid), "")
			}
		}
	} else {
		set("progress", progressText(runNodeCounts(node), node.MaxProc), "")
		if procTime > 0 {
			set("proctime", FormatDuration(procTime), "")
			if elapsed > 0 {
				set("speedup", fmt.Sprintf("×%.1f", float64(procTime)/float64(elapsed)), "")
			}
		}
		maxProc := "no limit"
		if node.MaxProc >= 0 {
			maxProc = "at most " + strconv.Itoa(node.MaxProc)
		}
		set("processes", fmt.Sprintf("%d running, %s", node.NProc, maxProc), "")
		set("children_on_error", onErrorText(node.ChildrenOnError), "")
	}

	set("runner", node.Calculated.Runner, "")
	set("cwd", node.Calculated.CWD, "")
	set("time", timeText(node.Started, node.Finished, elapsed, rt.StatusActive(node.Status), now), "")
	set("settings", settingsText(node), "")

	set("provides", strings.Join(sortedList(node.Calculated.Provides), ", "), "")
	set("requires", strings.Join(sortedList(node.Calculated.Requires), ", "), "")
	waits := waitsToStart(node)
	if waits {
		set("missing", strings.Join(sortedList(node.MissingRequired), ", "), "waiting")
	}
	set("locks", locksText(sortedList(node.Calculated.RLocks), sortedList(node.Calculated.XLocks)), "")
	holders := func(locks []string) []string {
		for i, lock := range locks {
			if h := node.Tree.LockHolder(true, lock); h != nil {
				locks[i] += " (" + h.DisplayLabel() + ")"
			}
		}
		return locks
	}
	if waits {
		blocked := locksText(holders(sortedList(node.CannotRAcquire)), holders(sortedList(node.CannotXAcquire)))
		if w := node.FileWait; w != nil {
			if blocked != "" {
				blocked += " · "
			}
			blocked += fileWaitText(w, node.LockTimeout, now)
		}
		set("blocked", blocked, "waiting")
	}
	if node.HasFileLocks() {
		set("lock_timeout", lockTimeoutText(node.LockTimeout), "")
	}
	if !isRun && node.LockError != "" {
		set("result", node.LockError, "failed")
	}

	set("started", fmtTime(node.Started), "")
	set("finished", fmtTime(node.Finished), "")
	if !node.Started.IsZero() {
		set("elapsed", FormatDuration(elapsed), "")
	}
	set("on_error", onErrorText(node.OnError), "")
	if isRun {
		set("success_exit_codes", intsText(node.SuccessExitCodes), "")
		timeout := "no limit"
		if node.Timeout > 0 {
			timeout = rt.DurationText(node.Timeout)
		}
		set("timeout", timeout, "")
	}
	set("scheduler", node.SchedulerMessage, "")

	for id, pv := range v {
		if pv.Text == "" {
			delete(v, id)
		}
	}
	return v
}

// resultText tells how the process of a run node ended, and the state of the value ("success" or "failed"): its exit
// code, the signal that killed it, or why it could not be started (by the client or by the runner). It is "" while it
// runs, or before it was started.
func resultText(startError string, ps runner.ProcState, started, success, timedOut bool, timeout time.Duration) (
	string, string) {
	if startError != "" {
		return "could not start: " + startError, "failed"
	}
	if !started || ps.Alive() {
		return "", ""
	}
	if ps.Pid == 0 && ps.Error != "" {
		return "could not start: " + ps.Error, "failed"
	}
	text := ps.Error // e.g. "signal: interrupt"
	if ps.Exited && ps.ExitCode >= 0 && (ps.ExitCode != 0 || ps.Error == "") {
		text = "exit code " + rt.ExitCodeText(ps.ExitCode)
	}
	state := "success"
	if !success {
		state = "failed"
	}
	if timedOut {
		text += ", timed out after " + rt.DurationText(timeout)
		state = "failed"
	}
	return text, state
}

// runCounts are the numbers of run nodes below a node, by status
type runCounts struct {
	total, running, finished, failed int
}

// runNodeCounts counts the run nodes below a node
func runNodeCounts(node *rt.Node) runCounts {
	var c runCounts
	var count func(n *rt.Node)
	count = func(n *rt.Node) {
		for _, sub := range n.Nodes {
			if sub.Type == rt.TypeRun {
				c.total++
				switch {
				case sub.Status == rt.StatusRunning:
					c.running++
				case sub.Status == rt.StatusFailed:
					c.failed++
					c.finished++
				case rt.StatusFinished(sub.Status):
					c.finished++
				}
			}
			count(sub)
		}
	}
	count(node)
	return c
}

// progressText describes the run nodes below a seq/par node, e.g. "2 running (at most 3) · 4 of 7 finished · 1 failed"
func progressText(c runCounts, maxProc int) string {
	var parts []string
	if c.running > 0 {
		s := fmt.Sprintf("%d running", c.running)
		if maxProc >= 0 {
			s += fmt.Sprintf(" (at most %d)", maxProc)
		}
		parts = append(parts, s)
	}
	parts = append(parts, fmt.Sprintf("%d of %d finished", c.finished, c.total))
	if c.failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", c.failed))
	}
	return strings.Join(parts, " · ")
}

// timeText tells when a node started and finished, and how long it ran: "10:53:17 → 10:54:49 (01:32)", or
// "since 10:53:17 (00:33)" while it runs
func timeText(started, finished time.Time, elapsed time.Duration, active bool, now time.Time) string {
	if started.IsZero() {
		return ""
	}
	if active || finished.IsZero() || finished.Before(started) {
		return fmt.Sprintf("since %s (%s)", fmtTimeAt(started, now), FormatDuration(elapsed))
	}
	return fmt.Sprintf("%s → %s (%s)", fmtTimeAt(started, now), fmtTimeAt(finished, now), FormatDuration(elapsed))
}

// settingsText lists the settings of a node that differ from the default, e.g. "timeout 3s · on_error paused"
func settingsText(node *rt.Node) string {
	var parts []string
	if node.Timeout > 0 {
		parts = append(parts, "timeout "+rt.DurationText(node.Timeout))
	}
	if node.LockTimeout >= 0 && node.HasFileLocks() {
		parts = append(parts, "lock_timeout "+rt.DurationText(node.LockTimeout))
	}
	if node.OnError != rt.DefaultOnError {
		parts = append(parts, "on_error "+onErrorText(node.OnError))
	}
	if node.Type != rt.TypeRun {
		if node.ChildrenOnError != node.OnError {
			parts = append(parts, "children_on_error "+onErrorText(node.ChildrenOnError))
		}
		if node.MaxProc >= 0 {
			parts = append(parts, "max_proc "+strconv.Itoa(node.MaxProc))
		}
	}
	if !slices.Equal(node.SuccessExitCodes, []int{0}) {
		parts = append(parts, "success_exit_codes "+intsText(node.SuccessExitCodes))
	}
	return strings.Join(parts, " · ")
}

// onErrorText describes an on_error value, e.g. "failed, freeze the siblings"
func onErrorText(oe rt.OnError) string {
	s := strings.ToLower(rt.StatusName(oe.Status))
	if oe.Siblings != rt.OpNone {
		s += ", " + strings.ToLower(rt.OpName(oe.Siblings)) + " the siblings"
	}
	return s
}

// fileWaitText tells which lock file a node waits for, who holds it (as the lock file says), and since when: "file
// /srv/locks/build.lock (pid 1234, bela@host since ...), waiting since 10:53:17, 30m at most"
func fileWaitText(w *rt.FileWait, timeout time.Duration, now time.Time) string {
	s := "file " + w.Path
	if w.Holder != "" {
		s += " (" + w.Holder + ")"
	}
	s += ", waiting since " + fmtTimeAt(w.Since, now)
	if timeout >= 0 {
		s += ", " + rt.DurationText(timeout) + " at most"
	}
	return s
}

// lockTimeoutText describes a lock_timeout value
func lockTimeoutText(timeout time.Duration) string {
	switch {
	case timeout < 0:
		return "no limit"
	case timeout == 0:
		return "it does not wait"
	}
	return rt.DurationText(timeout)
}

// locksText lists read and exclusive locks: "read: a, b · exclusive: c"
// sortedList lists a set in alphabetical order. A set has no order of its own (it is a map), so without sorting the
// names would change places at every refresh of the screen.
func sortedList(s *set.Set[string]) []string {
	l := s.List()
	slices.Sort(l)
	return l
}

func locksText(read, exclusive []string) string {
	var parts []string
	if len(read) > 0 {
		parts = append(parts, "read: "+strings.Join(read, ", "))
	}
	if len(exclusive) > 0 {
		parts = append(parts, "exclusive: "+strings.Join(exclusive, ", "))
	}
	return strings.Join(parts, " · ")
}

// intsText lists numbers: "0, 1, 2"
func intsText(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}
