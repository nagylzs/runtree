package rt

import (
	"time"

	"github.com/nagylzs/runtree/internal/signal"
)

// HZ - when no event happens, then the scheduler will still try to schedule in HZ intervals.
// It is also used to update total elapsed times, so if you reduce this from one second, then
// the gui may not update total elapsed and speedup ratios every second!
const HZ = time.Second

// Run is the main scheduler loop. You need to call this as a goroutine, to start scheduling.
// Within this loop, the scheduler keeps processing nodes until there is nothing to be processed.
// Then it stops until it is awakened by a Schedule() call, or HZ elapses.
func (t *Tree) Run() {
	t.logger.Info("scheduler started", attrEvent, EventSchedulerStarted, "nodes", len(t.Nodes))
	t.running.Store(true)
	for !signal.IsStopping() && !t.stopped.Load() {
		t.Awake()
		time.Sleep(HZ)
	}
}

// StopScheduler stops the scheduler, it does not start nodes anymore (e.g. when runtree exits). A schedule cycle in
// progress is finished first. It must be called in unlocked state.
func (t *Tree) StopScheduler() {
	t.Lock("StopScheduler")
	defer t.UnLock()
	t.stopped.Store(true)
}

// Awake can be called manually to request a new schedule cycle.
// This is a debounced call, if you call it several times within a short amount of time, then
// possibly only some of the calls will be actually performed.
func (t *Tree) Awake() {
	t.awaker.Call(0)
}

// debouncedSchedule is the schedule cycle requested by Awake. It does nothing before Run: a status change before the
// run (e.g. --thaw, before the GUI exists) would start the nodes before the terminal helper is ready, and the GUI would
// get node events before its window is built (a nil pointer). Run awakes the scheduler at once anyway.
func (t *Tree) debouncedSchedule(_ int) {
	if !t.running.Load() {
		return
	}
	t.schedule()
}

// schedule must be called in unlocked state
func (t *Tree) schedule() {
	defer t.recoverPanic("scheduler")
	began := time.Now()
	var started *Node
	defer func() {
		t.logger.Debug("schedule cycle", "elapsed", time.Since(began), "started", started)
	}()

	t.Lock("schedule")
	defer t.UnLock()
	if t.stopped.Load() {
		return
	}

	// commit to total elapsed, and stop the processes that run longer than their timeout
	for _, node := range t.Nodes {
		node.commitTotalElapsed(true)
		node.checkTimeout()
	}

	// update all statuses dependencies and resource locks
	t.Root.updateStatusesDown(true)
	t.Root.updateBlockedAll(true)
	t.releaseUnusedFileLocks()

	// Find a runnable node, and lock the lock files that it needs. When another runtree holds one of them, the node of
	// that file waits (it is blocked now), and another node may be started instead.
	n := t.findRunnable(t.Root)
	for tries := 0; n != nil; tries++ {
		waits := t.lockFiles(n)
		if waits == nil {
			break
		}
		if waits.LockError != "" || tries > len(t.Nodes) {
			// it failed (lock_timeout): the statuses have changed, the next cycle goes on
			t.Awake()
			return
		}
		n = t.findRunnable(t.Root)
	}
	if n == nil {
		if t.unattended {
			t.checkEnd()
		}
		return
	}
	started = n
	_ = n.Start(true)
	t.releaseUnusedFileLocks() // none, unless a node above did not become running

	t.Awake() // probably not needed, starting the node will awake the scheduler anyway
}

// findRunnable must be called locked
func (t *Tree) findRunnable(n *Node) *Node {
	return t.findRunnableHold(n, nil)
}

// findRunnableHold is findRunnable, and it calls hold (when it is not nil) for each unfinished node where it stops:
// frozen, paused, blocked, or max_proc is reached
func (t *Tree) findRunnableHold(n *Node, hold func(n *Node)) *Node {
	if n == nil {
		return nil
	}

	if StatusFinished(n.Status) {
		n.SchedulerMessage = "finished"
		return nil
	}

	if n.Status == StatusFrozen {
		n.SchedulerMessage = "won't schedule"
		if hold != nil {
			hold(n)
		}
		return nil
	}

	if n.Status == StatusPaused {
		n.SchedulerMessage = "won't schedule"
		if hold != nil {
			hold(n)
		}
		return nil
	}

	// TODO: there might be a node type that does not create a process when it is started,
	// so maybe we should move this to findRunnableRun ? but then it won't be optimized that much
	if n.MaxProc >= 0 && n.NProc >= n.MaxProc {
		n.SchedulerMessage = "max proc reached"
		if hold != nil {
			hold(n)
		}
		return nil
	}

	if n.Blocked {
		n.SchedulerMessage = "blocked"
		if n.fileWaiting() {
			n.SchedulerMessage = fileLockMessage
		}
		if hold != nil {
			hold(n)
		}
		return nil
	}

	n.SchedulerMessage = ""

	switch n.Type {
	case TypeSeq:
		return t.findRunnableSeq(n, hold)
	case TypePar:
		return t.findRunnablePar(n, hold)
	case TypeRun:
		return t.findRunnableRun(n)
	}
	return nil
}

// findRunnableSeq returns the first sub-node of a seq node that is runnable
func (t *Tree) findRunnableSeq(n *Node, hold func(n *Node)) *Node {
	for _, c := range n.Nodes {
		// Even if c is active, it may contain par nodes that can have runnable items
		// so we look for runnable items inside...
		sn := t.findRunnableHold(c, hold)
		if sn != nil {
			return sn
		}
		// but we do not go to the next item unless this one is finished
		if !StatusFinished(c.Status) {
			return nil
		}
	}
	return nil
}

// findRunnablePar returns the first sub-node of a par node that is runnable
func (t *Tree) findRunnablePar(n *Node, hold func(n *Node)) *Node {
	for _, c := range n.Nodes {
		// we go over all items, and try to find any runnable
		// please note that c might already be active, but it may contain other par nodes
		// that are runnable
		sn := t.findRunnableHold(c, hold)
		if sn != nil {
			return sn
		}
	}
	return nil
}

// findRunnableRun returns the node if it can be started by the scheduler
func (t *Tree) findRunnableRun(n *Node) *Node {
	if n.Status == StatusWaiting {
		return n
	}
	return nil
}
