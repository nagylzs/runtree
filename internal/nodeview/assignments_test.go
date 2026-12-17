package nodeview

import (
	"slices"
	"testing"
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
