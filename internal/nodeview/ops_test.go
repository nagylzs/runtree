package nodeview

import (
	"strings"
	"testing"

	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
)

func TestOpTexts(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{OpLabel(rt.OpRun, false), "Run"},
		{OpLabel(rt.OpRun, true), "Re-run"},
		{OpLabel(rt.OpResetToWaiting, false), "Reset"},
		{OpTooltip(rt.OpThaw, false, true), "Thaw: it is Waiting again, for all the nodes below"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
	for _, op := range ManualOps {
		if OpLabel(op, false) == "" || !strings.Contains(OpTooltip(op, false, false), ": ") {
			t.Errorf("%s has no texts", rt.OpName(op))
		}
	}
}

func TestPerformOp(t *testing.T) {
	tree := loadTree(t, testTree)
	root, web := node(t, tree, "deploy"), node(t, tree, "web")
	err := PerformOp(web, rt.OpThaw, false, nil)
	if err == nil || err.Error() != "Operation Thaw is not allowed on this node." {
		t.Errorf("thaw of a waiting node: %v", err)
	}
	if err := PerformOp(root, rt.OpFreeze, true, nil); err != nil {
		t.Fatal(err)
	}
	if web.Status != rt.StatusFrozen {
		t.Errorf("the node below is %s after the recursive freeze", rt.StatusName(web.Status))
	}
}

// A signal to the nodes without a process says nothing; a finished tree does not allow it
func TestSendSignalNotRunning(t *testing.T) {
	tree := loadTree(t, testTree)
	root, web := node(t, tree, "deploy"), node(t, tree, "web")
	var messages []string
	show := func(m string) { messages = append(messages, m) }
	SendSignal(web, "SIGINT", false, show)
	SendSignal(root, "SIGINT", true, show)
	if len(messages) != 0 {
		t.Errorf("before the start: %q", messages)
	}
	if err := PerformOp(root, rt.OpSkip, true, nil); err != nil {
		t.Fatal(err)
	}
	SendSignal(root, "SIGINT", true, show)
	if len(messages) != 1 || messages[0] != "Operation Signal is not allowed on this node." {
		t.Errorf("after the end: %q", messages)
	}
}

// Before an operation that unprovides resources, the user is asked what to unprovide
func TestPlanUnprovide(t *testing.T) {
	tree := loadTree(t, testTree)
	db := node(t, tree, "db")
	if info := PlanUnprovide(db, rt.OpSkip, false); info != nil {
		t.Errorf("nothing is provided yet: %+v", info)
	}
	if err := PerformOp(db, rt.OpSkip, false, nil); err != nil {
		t.Fatal(err)
	}
	info := PlanUnprovide(db, rt.OpResetToWaiting, false)
	if info == nil {
		t.Fatalf("the reset of %s unprovides nothing", db.Id)
	}
	if info.Title != "Reset to waiting" || info.Button != "Reset" || len(info.Resources) != 1 ||
		info.Resources[0].Name != "database" ||
		!strings.HasPrefix(info.Resources[0].Details, "provided by Create the database, required by echo") {
		t.Errorf("the plan: %+v", info)
	}
	if info := PlanUnprovide(db, rt.OpThaw, false); info != nil {
		t.Errorf("an operation that is not allowed: %+v", info)
	}
}

// Which properties are shown, with and without Show all
func TestPropertyVisible(t *testing.T) {
	byID := make(map[string]Property)
	for _, p := range Properties {
		byID[p.ID] = p
	}
	for _, tc := range []struct {
		id, value   string
		normal, all bool
	}{
		{"command", "", false, false},
		{"command", "make", true, true},
		{"on_error", "failed", false, true},
		{"settings", "timeout 3s", true, false},
		{"runner", runner.LocalAddress, false, true},
		{"runner", "ssh://host", true, true},
	} {
		p, v := byID[tc.id], PropertyValue{Text: tc.value}
		if normal, all := p.Visible(v, false), p.Visible(v, true); normal != tc.normal || all != tc.all {
			t.Errorf("%s %q: %v, with Show all %v", tc.id, tc.value, normal, all)
		}
	}
}
