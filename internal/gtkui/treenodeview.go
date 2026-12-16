package gtkui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
)

const IconExpanded = "pan-down-symbolic"
const IconCollapsed = "pan-end-symbolic"
const IconShowInTree = "find-location-symbolic"

// TreeNodeView is a widget that can display a Node.
// You can create your composite widget and use it as a TreeNodeView.
type TreeNodeView struct {
	*gtk.Box              // the row in the navigator: it has the size of the row (see NodeNavigator.place)
	content      *gtk.Box // what the row shows, it fills the row; its own size is the size that its content needs
	hbox         *gtk.Box
	treeView     *NodeNavigator
	expander     *gtk.ToggleButton
	toggled      glib.SignalHandle // of the expander, blocked while Update sets it
	showInTree   *gtk.Button       // instead of the expander when the navigator shows a list
	icon         *gtk.Image
	titleLabel   *gtk.Label
	typeLabel    *gtk.Label
	status       *gtk.Box // the status of the node: the terminal mark and the status label
	termMark     *gtk.DrawingArea
	statusLabel  *gtk.Label
	elapsedLabel *gtk.Label
	shown        nodeViewState // what the widgets show, see Update
	Node         *rt.Node
	Selected     bool
	searchText   nodeview.Text // what the search of the navigator looks in (nodeview.SearchText)
	inContext    bool          // a parent of the nodes that the search found, it does not match (see setSearchContext)

	// the position and the size in the navigator (see NodeNavigator.place)
	x, y, width, height float64
}

// nodeViewState is what a TreeNodeView shows. Update changes only the widgets whose part of it changed: the navigator
// updates every node every second, and some changes restyle or redraw a widget even when the result is the same
// (removing and adding its CSS class, resetting its state flags); over a remote X server or VNC, every redraw goes over
// the network.
type nodeViewState struct {
	nodeview.Row
	selected, inList bool
}

// NewTreeNodeView creates the row of a node (with the tree locked)
func NewTreeNodeView(tv *NodeNavigator, node *rt.Node) *TreeNodeView {
	tl := gtk.NewLabel("")
	tl.SetHExpand(true)
	tl.SetHAlign(gtk.AlignStart)
	tl.SetVAlign(gtk.AlignCenter)

	// the type, the status and the elapsed time follow each other; the spare width (when the title is wider) is after
	// the elapsed time
	tyl := gtk.NewLabel("")
	tyl.SetHAlign(gtk.AlignStart)
	tyl.SetVAlign(gtk.AlignCenter)
	tyl.AddCSSClass("type-label")
	tyl.AddCSSClass("node-status")
	tyl.SetVisible(node.Type != rt.TypeRun)

	sl := gtk.NewLabel("")
	sl.SetVAlign(gtk.AlignCenter)
	tm := newTermMark()
	tm.SetVisible(false)
	sbx := gtk.NewBox(gtk.OrientationHorizontal, 0)
	sbx.SetHAlign(gtk.AlignStart)
	sbx.SetVAlign(gtk.AlignCenter)
	sbx.AddCSSClass("status-label")
	sbx.AddCSSClass("node-status")
	sbx.Append(tm)
	sbx.Append(sl)

	el := gtk.NewLabel("")
	el.AddCSSClass("node-elapsed")
	el.SetHExpand(true)
	el.SetHAlign(gtk.AlignStart)
	el.SetVAlign(gtk.AlignStart)

	bxSecondRow := gtk.NewBox(gtk.OrientationHorizontal, 5)
	bxSecondRow.Append(tyl)
	bxSecondRow.Append(sbx)
	bxSecondRow.Append(el)

	bxRows := gtk.NewBox(gtk.OrientationVertical, 0)
	bxRows.SetHExpand(true)
	bxRows.SetHAlign(gtk.AlignStart)
	bxRows.SetVAlign(gtk.AlignCenter)
	bxRows.Append(tl)
	bxRows.Append(bxSecondRow)

	exp := gtk.NewToggleButton()
	exp.SetActive(node.Expanded)

	var icon *gtk.Image
	if node.HasChild() {
		icon = gtk.NewImageFromIconName(IconCollapsed)
		exp.SetChild(icon)
	} else {
		icon = gtk.NewImage()
		exp.SetChild(icon)
	}

	show := gtk.NewButtonFromIconName(IconShowInTree)
	show.SetTooltipText("Show it in the tree")
	show.SetVisible(false)

	bxExpanderAndRows := gtk.NewBox(gtk.OrientationHorizontal, 0)
	bxExpanderAndRows.SetHExpand(true)
	bxExpanderAndRows.SetVAlign(gtk.AlignCenter)
	bxExpanderAndRows.Append(exp)
	bxExpanderAndRows.Append(show)
	bxExpanderAndRows.Append(bxRows)
	bxExpanderAndRows.AddCSSClass("node")

	// The size request of the row is on this box, not on the content: GTK measures a widget at least as large as its
	// size request, so the content could not tell that it needs less when the row gets narrower.
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.Append(bxExpanderAndRows)

	nw := &TreeNodeView{
		Box:          row,
		content:      bxExpanderAndRows,
		hbox:         bxRows,
		treeView:     tv,
		expander:     exp,
		showInTree:   show,
		icon:         icon,
		titleLabel:   tl,
		typeLabel:    tyl,
		status:       sbx,
		termMark:     tm,
		statusLabel:  sl,
		elapsedLabel: el,
		Node:         node,
		Selected:     false,
		searchText:   nodeview.SearchText(node),
	}
	nw.toggled = exp.ConnectToggled(nw.toggleExpanded)
	show.ConnectClicked(func() {
		defer recoverPanic("show in the tree")
		Application.pane.ShowInTree(node)
	})

	gc := gtk.NewGestureClick()
	nw.AddController(gc)
	gc.ConnectPressed(nw.afterClicked)

	nw.Update(false, "NewTreeNodeView")
	return nw
}

// toggleExpanded is called from a gtk signal, while the tree is unlocked
func (nw *TreeNodeView) toggleExpanded() {
	expanded := nw.expander.Active()
	node := nw.Node
	if node.Expanded != expanded {
		node.LockTree("afterNodeClicked")
		node.Expanded = expanded
		node.UnLockTree()
	}
	if node.Expanded != expanded {
		nw.Update(true, "toggleExpanded")
		nw.treeView.EnqueueLayoutItems()
	}

}

// Update will update an existing TreeNodeView so that it displays the given Node.
func (nw *TreeNodeView) Update(lockTree bool, who string) {
	node := nw.Node

	if lockTree {
		node.RLockTree(who + " -> Update")
	}
	row := nodeview.NewRow(node)
	if lockTree {
		node.RUnlockTree()
	}
	nw.show(nodeViewState{Row: row, selected: nw.Selected, inList: nw.treeView.showsList()})
}

// show changes the widgets whose part of the state changed (a zero shown state shows everything)
func (nw *TreeNodeView) show(st nodeViewState) {
	old, first := nw.shown, nw.shown == nodeViewState{}
	nw.shown = st
	if first || st.Title != old.Title {
		nw.titleLabel.SetText(st.Title)
	}
	if first || st.StatusText != old.StatusText {
		nw.statusLabel.SetText(st.StatusText)
	}
	if first || st.HasTerm != old.HasTerm {
		nw.termMark.SetVisible(st.HasTerm)
	}
	if first || st.Status != old.Status {
		if !first {
			nw.status.RemoveCSSClass(statusClass(old.Status))
		}
		nw.status.AddCSSClass(statusClass(st.Status))
	}
	if first || st.Tooltip != old.Tooltip {
		nw.status.SetTooltipText(st.Tooltip)
	}
	if first || st.TypeName != old.TypeName {
		nw.typeLabel.SetText(st.TypeName)
	}
	if first || st.selected != old.selected {
		if st.selected {
			nw.content.SetStateFlags(gtk.StateFlagChecked, false)
		} else {
			nw.content.UnsetStateFlags(gtk.StateFlagChecked)
		}
	}
	if first || st.Elapsed != old.Elapsed {
		nw.elapsedLabel.SetText(st.Elapsed)
		nw.elapsedLabel.SetVisible(st.Elapsed != "")
	}
	if first || st.inList != old.inList {
		nw.expander.SetVisible(!st.inList)
		nw.showInTree.SetVisible(st.inList)
	}
	if first || st.HasChild != old.HasChild {
		nw.expander.SetSensitive(st.HasChild)
	}
	// Expanded is also changed by the scheduler (expand_on_active, collapse_on_finished) and by ShowNode
	if nw.expander.Active() != st.Expanded {
		nw.expander.HandlerBlock(nw.toggled)
		nw.expander.SetActive(st.Expanded)
		nw.expander.HandlerUnblock(nw.toggled)
	}
	if st.HasChild && (first || st.Expanded != old.Expanded) {
		if st.Expanded {
			nw.icon.SetFromIconName(IconExpanded)
		} else {
			nw.icon.SetFromIconName(IconCollapsed)
		}
	}
}

// setSearchContext fades the row of a node that the search shows only because it is a parent of the nodes that it
// found
func (nw *TreeNodeView) setSearchContext(inContext bool) {
	if nw.inContext == inContext {
		return
	}
	nw.inContext = inContext
	if inContext {
		nw.content.AddCSSClass("search-context")
	} else {
		nw.content.RemoveCSSClass("search-context")
	}
}

func (nw *TreeNodeView) afterClicked(nPress int, x, y float64) {
	nw.treeView.afterNodeClicked(nw, nPress, x, y)
}

// statusClass is the CSS class of a status (main.css)
func statusClass(status rt.Status) string {
	return "status-" + strings.ToLower(rt.StatusName(status))
}
