package nodeview

import (
	"slices"
	"testing"

	"github.com/nagylzs/runtree/internal/rt"
)

func TestAssignments(t *testing.T) {
	if got := Assignments[string](nil); len(got) != 0 {
		t.Errorf("without variables: %q", got)
	}
	want := []string{`a=""`, `b="two words"`, `c="{x}"`, `d="3"`}
	if got := Assignments(map[string]any{"d": 3, "c": "{x}", "a": "", "b": "two words"}); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// The defaults are marked, and the ones that the envs of the node override are left out
func TestEnvAssignments(t *testing.T) {
	n := &rt.Node{Calculated: rt.Calculated{
		Envs:    map[string]string{"STAGE": "dev", "B": "", "C": ""},
		DefEnvs: map[string]string{"STAGE": "test", "A": "x", "B": "y"},
	}}
	want := []string{`A="x" (default, if it is not set)`, `B="y" (default, if it is not set)`, `C=""`, `STAGE="dev"`}
	if got := EnvAssignments(n); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := EnvAssignments(&rt.Node{}); len(got) != 0 {
		t.Errorf("without environment variables: %q", got)
	}
}

// The variables that are set from the command line are marked
func TestVarAssignments(t *testing.T) {
	root := &rt.Node{}
	n := &rt.Node{Calculated: rt.Calculated{
		Vars: map[string]any{"branch": "release", "host": "web01", "skip": true, "own": "x"},
		VarSources: map[string]rt.VarSource{
			"branch": {Node: root, Prop: rt.VarSourceOption},
			"host":   {Node: root, Prop: rt.VarSourceFile + " settings.yml#/deploy"},
			"skip":   {Node: root, Prop: "def_vars"},
		},
	}}
	want := []string{`branch="release" (command line)`, `host="web01" (command line, --vars-file settings.yml#/deploy)`,
		`own="x"`, `skip="true"`}
	if got := VarAssignments(n); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
