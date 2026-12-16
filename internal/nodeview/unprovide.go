package nodeview

import (
	"fmt"
	"strings"

	"github.com/nagylzs/runtree/internal/rt"
)

// UnprovideInfo is the displayed part of the plan of an operation that unprovides resources (rt.UnprovidePlan). It is
// collected while the tree is locked.
type UnprovideInfo struct {
	Title     string // of the dialog
	Question  string
	Button    string // the label of the button that performs the operation
	Resources []UnprovideResource
	Running   []string // reset to waiting: labels of the running nodes, they will not be reset
}

type UnprovideResource struct {
	Name    string
	Details string // provided by, required by
}

// PlanUnprovide returns the information for the unprovide dialog, or nil when the dialog is not needed (the operation
// would not unprovide anything, or it is not allowed).
func PlanUnprovide(node *rt.Node, op rt.NodeOp, recursive bool) *UnprovideInfo {
	node.RLockTree("PlanUnprovide")
	defer node.RUnlockTree()

	if _, allowed := node.AllowedManualOps(true, recursive)[op]; !allowed {
		return nil
	}
	plan := node.PlanOp(op, true, recursive)
	if len(plan.Unprovide) == 0 {
		return nil
	}
	info := &UnprovideInfo{}
	const waitText = "Nodes that require an unprovided resource will wait until it is provided again."
	switch op {
	case rt.OpRun:
		info.Title, info.Button = "Run", "Run"
		if rt.StatusFinished(node.Status) {
			info.Title, info.Button = "Re-run", "Re-run"
		}
		info.Question = fmt.Sprintf("%d resource(s) provided by this node or its parents will not be provided "+
			"while it runs. "+waitText, len(plan.Unprovide))
	default:
		info.Title, info.Button = "Reset to waiting", "Reset"
		info.Question = fmt.Sprintf("The nodes that will be reset have provided %d resource(s). "+waitText,
			len(plan.Unprovide))
	}
	for _, r := range plan.Unprovide {
		details := "provided by " + nodeLabels(r.ProvidedBy)
		if len(r.RequiredBy) > 0 {
			details += ", required by " + nodeLabels(r.RequiredBy)
		}
		info.Resources = append(info.Resources, UnprovideResource{Name: r.Name, Details: details})
	}
	for _, n := range plan.Running {
		info.Running = append(info.Running, nodeLabel(n))
	}
	return info
}

// nodeLabel returns a short label for the node
func nodeLabel(n *rt.Node) string {
	const maxLen = 40
	label := []rune(n.DisplayLabel())
	if len(label) > maxLen {
		return string(label[:maxLen-1]) + "…"
	}
	return string(label)
}

// nodeLabels returns the short labels of (at most 5) nodes
func nodeLabels(nodes []*rt.Node) string {
	const maxNodes = 5
	labels := make([]string, 0, maxNodes)
	for i, n := range nodes {
		if i == maxNodes {
			labels = append(labels, fmt.Sprintf("and %d more", len(nodes)-maxNodes))
			break
		}
		labels = append(labels, nodeLabel(n))
	}
	return strings.Join(labels, ", ")
}
