package nodeview

import (
	"errors"
	"fmt"

	"github.com/nagylzs/runtree/internal/rt"
)

// ManualOps are the manual operations that the frontends offer, in their order
var ManualOps = []rt.NodeOp{rt.OpRun, rt.OpSignal, rt.OpFreeze, rt.OpThaw, rt.OpSkip, rt.OpSuccess, rt.OpFail,
	rt.OpResetToWaiting}

// OpLabel is the label of an operation; rerun is for Run on a finished node
func OpLabel(op rt.NodeOp, rerun bool) string {
	switch {
	case op == rt.OpRun && rerun:
		return "Re-run"
	case op == rt.OpResetToWaiting:
		return "Reset"
	}
	return rt.OpName(op)
}

// OpTooltip explains an operation
func OpTooltip(op rt.NodeOp, rerun, recursive bool) string {
	var s string
	switch op {
	case rt.OpRun:
		s = "Run: start it now"
		if rerun {
			s = "Re-run: start it again"
		}
	case rt.OpSignal:
		s = "Signal: send a signal to the process (e.g. SIGINT, like Ctrl+C)"
	case rt.OpFreeze:
		s = "Freeze: the scheduler does not start it until it is thawed"
	case rt.OpThaw:
		s = "Thaw: it is Waiting again"
	case rt.OpSkip:
		s = "Skip: finish it without running it"
	case rt.OpSuccess:
		s = "Success: the final status of a paused node is Success"
	case rt.OpFail:
		s = "Fail: the final status of a paused node is Failed"
	case rt.OpResetToWaiting:
		s = "Reset to waiting: the scheduler starts it again when it can"
	}
	if recursive {
		s += ", for all the nodes below"
	}
	return s
}

// PerformOp performs a manual operation on a node, if it is allowed. It locks the tree.
func PerformOp(node *rt.Node, op rt.NodeOp, recursive bool, args *rt.OpArgs) error {
	node.LockTree("PerformOp")
	defer node.UnLockTree()
	if _, allowed := node.AllowedManualOps(true, recursive)[op]; !allowed {
		return errNotAllowed(op)
	}
	_, err := node.PerformOp(op, true, recursive, true, args)
	return err
}

func errNotAllowed(op rt.NodeOp) error {
	return errors.New("Operation " + rt.OpName(op) + " is not allowed on this node.")
}

// SendSignal sends a signal to the process of a node, or to every process below it (recursive), if it is allowed. It
// locks the tree, and calls show with the messages for the user while the tree is locked.
func SendSignal(node *rt.Node, name string, recursive bool, show func(message string)) {
	node.LockTree("SendSignal")
	defer node.UnLockTree()
	if !recursive && node.Client == nil {
		if node.Starting(true) {
			show(nodeLabel(node) + " is still connecting to its runner")
		}
		return
	}
	if _, allowed := node.AllowedManualOps(true, recursive)[rt.OpSignal]; !allowed {
		show(errNotAllowed(rt.OpSignal).Error())
		return
	}
	sendSignal(node, name, recursive, show)
}

func sendSignal(node *rt.Node, name string, recursive bool, show func(message string)) {
	sent, err := node.SendSignal(true, name)
	if err != nil {
		show("Failed to send signal: " + err.Error())
	} else if sent {
		show(fmt.Sprintf("Sending signal %s to %s", name, nodeLabel(node)))
	}
	if recursive {
		for _, sub := range node.Nodes {
			sendSignal(sub, name, true, show)
		}
	}
}
