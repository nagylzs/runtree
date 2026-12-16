package nodeview

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nagylzs/runtree/internal/rt"
)

// NavMode is a view of the nodes: the tree, or a list of the nodes in a status
type NavMode = uint

const (
	NavModeTree NavMode = iota
	NavModeWaiting
	NavModeFrozen
	NavModeRunning
	NavModeSuccess
	NavModeFailed
	NavModeSkipped
	NavModePaused
	NavModeBlocked // the nodes that wait for a required resource or a lock (rt.Node.Blocked), not a status
)

// AllListNavModes are the modes that list nodes, in the order of their buttons
var AllListNavModes = []NavMode{
	NavModeWaiting,
	NavModeBlocked,
	NavModeFrozen,
	NavModeRunning,
	NavModeSuccess,
	NavModeFailed,
	NavModeSkipped,
	NavModePaused,
}

func NavModeToStatus(mode NavMode) rt.Status {
	switch mode {
	case NavModeTree:
		panic("there is no status for NavModeTree")
	case NavModeWaiting:
		return rt.StatusWaiting
	case NavModeFrozen:
		return rt.StatusFrozen
	case NavModeRunning:
		return rt.StatusRunning
	case NavModeSuccess:
		return rt.StatusSuccess
	case NavModeFailed:
		return rt.StatusFailed
	case NavModeSkipped:
		return rt.StatusSkipped
	case NavModePaused:
		return rt.StatusPaused
	default:
		panic("NavModeToStatus: invalid NavMode")
	}
}

func NavModeName(navMode NavMode) string {
	switch navMode {
	case NavModeTree:
		return "Tree"
	case NavModeBlocked:
		return "Blocked"
	}
	return rt.StatusName(NavModeToStatus(navMode))
}

// NavModeTooltip explains what a mode shows
func NavModeTooltip(navMode NavMode) string {
	switch navMode {
	case NavModeTree:
		return "Show the nodes in a tree"
	case NavModeBlocked:
		return "Show the nodes that wait for a required resource or a lock in a list"
	}
	return "Show the " + rt.StatusName(NavModeToStatus(navMode)) + " nodes in a list"
}

// waitsToStart tells if the scheduler may still start a node, or the sub-nodes of a seq/par node. Blocked and the
// missing resources and locks are calculated for every node (e.g. a finished one whose lock is held by another node),
// but they are interesting only for these.
func waitsToStart(node *rt.Node) bool {
	return node.Status == rt.StatusWaiting || node.Status == rt.StatusFrozen ||
		node.Type != rt.TypeRun && node.Status == rt.StatusRunning
}

// ListShows tells if a list mode shows a node (it must be called with the tree locked)
func ListShows(mode NavMode, node *rt.Node, onlyRunNodes bool) bool {
	if onlyRunNodes && node.Type != rt.TypeRun {
		return false
	}
	if mode == NavModeBlocked {
		return node.Blocked && waitsToStart(node)
	}
	return node.Status == NavModeToStatus(mode)
}

// AttentionModes are the lists of the nodes that may need the user: next to the view switcher, a button shows how
// many nodes they have (when they have any), and opens the list
var AttentionModes = []NavMode{NavModeFailed, NavModePaused}

// NavModeCounts returns the number of the nodes in the tree and in each list (with the tree locked)
func NavModeCounts(nodes []*rt.Node, onlyRun bool) map[NavMode]int {
	counts := make(map[NavMode]int)
	counts[NavModeTree] = len(nodes)
	for _, node := range nodes {
		for _, nm := range AllListNavModes {
			if ListShows(nm, node, onlyRun) {
				counts[nm]++
			}
		}
	}
	return counts
}

// AttentionTooltip is the tooltip of the button of an attention mode, e.g. "3 failed run nodes: show them"
func AttentionTooltip(mode NavMode, count int, onlyRun bool) string {
	what, them := "node", "it"
	if onlyRun {
		what = "run node"
	}
	if count != 1 {
		what, them = what+"s", "them"
	}
	return fmt.Sprintf("%d %s %s: show %s", count, strings.ToLower(NavModeName(mode)), what, them)
}

// FoundText tells how many nodes the search found
func FoundText(n int) string {
	switch n {
	case 0:
		return "Not found"
	case 1:
		return "1 node found"
	}
	return strconv.Itoa(n) + " nodes found"
}
