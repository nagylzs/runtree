package gtkui

import (
	"strings"
	"testing"

	"github.com/nagylzs/runtree/internal/nodeview"
)

// The buttons of the failed and the paused nodes have the color of the status
func TestAttentionButtons(t *testing.T) {
	for _, mode := range nodeview.AttentionModes {
		if class := ".status-" + strings.ToLower(nodeview.NavModeName(mode)) + " {"; !strings.Contains(mainCss, class) {
			t.Errorf("main.css has no %s", class)
		}
	}
	if !strings.Contains(mainCss, "button.attention {") {
		t.Error("main.css has no rule for the attention buttons")
	}

	pause := drawnIcon(iconPause)
	for _, p := range [][2]float64{{5, 8}, {11, 8}} {
		if !pause(p[0], p[1]) {
			t.Errorf("the pause icon is not drawn at %v", p)
		}
	}
	if pause(8, 8) {
		t.Error("the pause icon has no gap between its bars")
	}
}
