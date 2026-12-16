package nodeview

import (
	"testing"

	"github.com/nagylzs/runtree/internal/rt"
)

// The lists show the nodes in their status, and the Blocked list the nodes that wait for a resource or a lock
func TestListShows(t *testing.T) {
	for _, tc := range []struct {
		name    string
		node    rt.Node
		mode    NavMode
		onlyRun bool
		want    bool
	}{
		{"waiting", rt.Node{Type: rt.TypeRun, Status: rt.StatusWaiting}, NavModeWaiting, true, true},
		{"waiting, not failed", rt.Node{Type: rt.TypeRun, Status: rt.StatusWaiting}, NavModeFailed, true, false},
		{"a seq with run nodes only", rt.Node{Type: rt.TypeSeq, Status: rt.StatusRunning}, NavModeRunning, true, false},
		{"a seq", rt.Node{Type: rt.TypeSeq, Status: rt.StatusRunning}, NavModeRunning, false, true},
		{"blocked", rt.Node{Type: rt.TypeRun, Status: rt.StatusWaiting, Blocked: true}, NavModeBlocked, true, true},
		{"not blocked", rt.Node{Type: rt.TypeRun, Status: rt.StatusWaiting}, NavModeBlocked, true, false},
		{"blocked and frozen", rt.Node{Type: rt.TypeRun, Status: rt.StatusFrozen, Blocked: true}, NavModeBlocked,
			true, true},
		{"blocked but finished", rt.Node{Type: rt.TypeRun, Status: rt.StatusSuccess, Blocked: true}, NavModeBlocked,
			true, false},
		{"blocked but running", rt.Node{Type: rt.TypeRun, Status: rt.StatusRunning, Blocked: true}, NavModeBlocked,
			true, false},
		{"a running par that waits for a lock", rt.Node{Type: rt.TypePar, Status: rt.StatusRunning, Blocked: true},
			NavModeBlocked, false, true},
		{"a blocked waiting node is waiting too", rt.Node{Type: rt.TypeRun, Status: rt.StatusWaiting, Blocked: true},
			NavModeWaiting, true, true},
	} {
		if got := ListShows(tc.mode, &tc.node, tc.onlyRun); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if NavModeName(NavModeBlocked) != "Blocked" || NavModeName(NavModeTree) != "Tree" ||
		NavModeName(NavModePaused) != "Paused" {
		t.Error("the names of the modes")
	}
}

// The view switcher counts the nodes of the lists like the lists show them: with "Run nodes only", a failed par is
// not counted (its failed run node is)
func TestNavModeCounts(t *testing.T) {
	nodes := []*rt.Node{
		{Type: rt.TypePar, Status: rt.StatusFailed},
		{Type: rt.TypeRun, Status: rt.StatusFailed},
		{Type: rt.TypeRun, Status: rt.StatusFailed},
		{Type: rt.TypeRun, Status: rt.StatusPaused},
		{Type: rt.TypeRun, Status: rt.StatusRunning},
		{Type: rt.TypeRun, Status: rt.StatusWaiting, Blocked: true},
	}
	counts := NavModeCounts(nodes, true)
	for mode, want := range map[NavMode]int{NavModeTree: 6, NavModeFailed: 2, NavModePaused: 1, NavModeRunning: 1,
		NavModeWaiting: 1, NavModeBlocked: 1, NavModeSuccess: 0} {
		if counts[mode] != want {
			t.Errorf("run nodes only: %s: %d, want %d", NavModeName(mode), counts[mode], want)
		}
	}
	if got := NavModeCounts(nodes, false)[NavModeFailed]; got != 3 {
		t.Errorf("all nodes: Failed: %d, want 3", got)
	}
}

// The buttons of the failed and the paused nodes tell what they show
func TestAttentionTooltip(t *testing.T) {
	for _, tc := range []struct {
		mode    NavMode
		count   int
		onlyRun bool
		want    string
	}{
		{NavModeFailed, 3, true, "3 failed run nodes: show them"},
		{NavModeFailed, 1, true, "1 failed run node: show it"},
		{NavModePaused, 1, false, "1 paused node: show it"},
		{NavModePaused, 2, false, "2 paused nodes: show them"},
	} {
		if got := AttentionTooltip(tc.mode, tc.count, tc.onlyRun); got != tc.want {
			t.Errorf("AttentionTooltip(%s, %d, %v) = %q, want %q", NavModeName(tc.mode), tc.count, tc.onlyRun, got,
				tc.want)
		}
	}
}
