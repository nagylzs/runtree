package gtkui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
)

// showUnprovideDialog asks which provided resources should be unprovided, and performs the operation (reset to
// waiting, run) on the node when confirmed. It must be called from the main gtk loop.
func showUnprovideDialog(node *rt.Node, op rt.NodeOp, recursive bool, info *nodeview.UnprovideInfo) {
	dialog := newDialogWindow(info.Title)
	dialog.SetResizable(true)

	question := newWrappedLabel(info.Question)

	rbAll := gtk.NewCheckButtonWithLabel("Unprovide all provided resources")
	rbSelect := gtk.NewCheckButtonWithLabel("Select resources to unprovide")
	rbSelect.SetGroup(rbAll)
	rbAll.SetActive(true)

	list := gtk.NewBox(gtk.OrientationVertical, 8)
	list.SetMarginStart(24)
	checks := make([]*gtk.CheckButton, len(info.Resources))
	for i, r := range info.Resources {
		check := gtk.NewCheckButtonWithLabel(r.Name)
		check.SetActive(true)
		details := newWrappedLabel(r.Details)
		details.SetMarginStart(28) // under the label of the check button
		details.AddCSSClass("dim-label")
		list.Append(check)
		list.Append(details)
		checks[i] = check
	}
	list.SetSensitive(false)
	rbSelect.ConnectToggled(func() {
		list.SetSensitive(rbSelect.Active())
	})
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetMaxContentHeight(300)
	scroll.SetChild(list)

	btnCancel := gtk.NewButtonWithLabel("Cancel")
	btnPerform := gtk.NewButtonWithLabel(info.Button)
	btnPerform.AddCSSClass("suggested-action")

	box := newDialogBox()
	box.Append(question)
	box.Append(rbAll)
	box.Append(rbSelect)
	box.Append(scroll)
	if len(info.Running) > 0 {
		box.Append(newWrappedLabel("These nodes are running, they will not be reset: " +
			strings.Join(info.Running, ", ")))
	}
	box.Append(newDialogButtons(btnCancel, btnPerform))
	dialog.SetChild(box)

	btnCancel.ConnectClicked(func() {
		dialog.Close()
	})
	btnPerform.ConnectClicked(func() {
		var args *rt.OpArgs // nil: unprovide all
		if rbSelect.Active() {
			names := make([]string, 0, len(checks))
			for i, check := range checks {
				if check.Active() {
					names = append(names, info.Resources[i].Name)
				}
			}
			args = &rt.OpArgs{Unprovide: names}
		}
		dialog.Close()
		// The tree may have changed since the dialog was opened, PerformOp checks everything again.
		performOp(node, op, recursive, args)
	})

	// Cancel is the default, so that an accidental Enter does not do anything.
	dialog.SetDefaultWidget(btnCancel)
	dialog.Present()
	btnCancel.GrabFocus()
}
