package gtkui

import (
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
)

// propertyRow shows a property (nodeview.Properties)
type propertyRow struct {
	name  *gtk.Label
	value *gtk.Label
	copy  *gtk.Button
}

type NodeFrameProperites struct {
	*gtk.Box
	frame    *NodeFrame
	tabLabel *gtk.Label
	rows     map[string]*propertyRow
	showAll  *gtk.CheckButton
}

func NewNodeFrameProperties() *NodeFrameProperites {
	grid := gtk.NewGrid()
	grid.SetRowSpacing(6)
	grid.SetColumnSpacing(12)
	grid.SetHExpand(true)

	p := &NodeFrameProperites{
		Box:      gtk.NewBox(gtk.OrientationVertical, 8),
		tabLabel: gtk.NewLabel("Properties"),
		rows:     make(map[string]*propertyRow, len(nodeview.Properties)),
	}
	p.SetMarginTop(6)
	p.SetMarginStart(6)
	p.SetMarginEnd(6)
	for i, prop := range nodeview.Properties {
		r := &propertyRow{name: gtk.NewLabel(prop.Name), value: gtk.NewLabel("")}
		r.name.AddCSSClass("prop-name")
		r.name.SetWrap(true)
		r.name.SetMaxWidthChars(12) // the long names wrap, the values get the width
		r.name.SetXAlign(0)
		r.name.SetYAlign(0)
		r.name.SetVAlign(gtk.AlignStart)
		if prop.Tooltip != "" {
			r.name.SetTooltipText(prop.Tooltip)
		}
		r.value.SetXAlign(0)
		r.value.SetVAlign(gtk.AlignStart)
		r.value.SetHExpand(true)
		r.value.SetWrap(true)
		r.value.SetWrapMode(pango.WrapWordChar)
		r.value.SetSelectable(true) // and focusable: Ctrl+C copies the selection
		grid.Attach(r.name, 0, i, 1, 1)
		grid.Attach(r.value, 1, i, 1, 1)
		if prop.Copy {
			r.copy = gtk.NewButton()
			r.copy.SetChild(newOpIconView(iconCopy))
			r.copy.SetTooltipText("Copy")
			r.copy.SetVAlign(gtk.AlignStart)
			r.copy.AddCSSClass("flat")
			value := r.value
			r.copy.ConnectClicked(func() {
				value.Clipboard().SetText(value.Text())
				ShowToast("Copied to clipboard")
			})
			grid.Attach(r.copy, 2, i, 1, 1)
		}
		p.rows[prop.ID] = r
	}
	p.showAll = gtk.NewCheckButtonWithLabel("Show all")
	p.showAll.SetTooltipText("Show the details too: the default settings and the raw values")
	p.showAll.ConnectToggled(func() {
		p.updateGUI()
	})
	p.Append(grid)
	p.Append(p.showAll)
	p.setRowsVisible(false) // until a node is selected
	p.frame = NewNodeFrame(p.updateGUI)
	return p
}

// setRowsVisible shows or hides every row (and Show all)
func (p *NodeFrameProperites) setRowsVisible(visible bool) {
	for _, r := range p.rows {
		r.name.SetVisible(visible)
		r.value.SetVisible(visible)
		if r.copy != nil {
			r.copy.SetVisible(visible)
		}
	}
	p.showAll.SetVisible(visible)
}

func (p *NodeFrameProperites) TabLabel() gtk.Widgetter {
	return p.tabLabel
}

func (p *NodeFrameProperites) SetNode(node *rt.Node) {
	p.frame.SetNode(node)
}

func (p *NodeFrameProperites) updateGUI() {
	node := p.frame.Node()
	if node == nil {
		return
	}
	node.RLockTree("NodeFrameProperites.UpdateGUI")
	values := nodeview.PropertyValues(node, time.Now())
	node.RUnlockTree()
	p.showAll.SetVisible(true)

	showAll := p.showAll.Active()
	tabState := ""
	for _, prop := range nodeview.Properties {
		r := p.rows[prop.ID]
		v := values[prop.ID]
		visible := prop.Visible(v, showAll)
		r.name.SetVisible(visible)
		r.value.SetVisible(visible)
		if r.copy != nil {
			r.copy.SetVisible(visible)
		}
		if !visible {
			continue
		}
		setText(r.value, v.Text)
		setStateClass(r.value, v.State)
		// A colored value is a badge, not a bar. Only these: a wrapping label that does not fill its cell is made as
		// narrow as the height of the row allows (the row of a long name has two lines).
		halign := gtk.AlignFill
		if v.State != "" {
			halign = gtk.AlignStart
		}
		if r.value.HAlign() != halign {
			r.value.SetHAlign(halign)
		}
		switch {
		case v.State == "failed":
			tabState = "failed"
		case v.State == "waiting" && tabState != "failed":
			tabState = "waiting"
		case v.State == "success" && tabState == "":
			tabState = "success"
		}
	}
	setStateClass(p.tabLabel, tabState)
}

// setStateClass sets the status-<state> CSS class of a label (state "" removes it), when it changed
func setStateClass(l *gtk.Label, state string) {
	for _, s := range []string{"success", "failed", "waiting"} {
		has := l.HasCSSClass("status-" + s)
		if s == state && !has {
			l.AddCSSClass("status-" + s)
		} else if s != state && has {
			l.RemoveCSSClass("status-" + s)
		}
	}
}
