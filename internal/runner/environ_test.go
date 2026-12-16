//go:build !windows

package runner

import (
	"slices"
	"strings"
	"testing"
)

// The processes of the local runner get the environment of runtree, but not the hidden variables
func TestHideEnv(t *testing.T) {
	t.Setenv("RUNTREE_TEST_HIDDEN", "hidden")
	t.Setenv("RUNTREE_TEST_SHOWN", "shown")
	HideEnv("RUNTREE_TEST_HIDDEN")
	l := newTestLocalRunner()
	_, output, exited := startLocal(t, l, "sh", "-c", `echo "[$RUNTREE_TEST_HIDDEN] [$RUNTREE_TEST_SHOWN]"`)
	waitExit(t, exited)
	if out := waitOutput(t, output); out != "[] [shown]\r\n" {
		t.Errorf("the output is %q", out)
	}
	waitServers(t, l)
}

// A variable that is set for the processes replaces the one of runtree
func TestSetEnv(t *testing.T) {
	t.Setenv("RUNTREE_TEST_TERM", "outer")
	SetEnv("RUNTREE_TEST_TERM", "inner")
	t.Cleanup(func() { delete(setEnv, "RUNTREE_TEST_TERM") })
	var got []string
	for _, kv := range environ() {
		if strings.HasPrefix(kv, "RUNTREE_TEST_TERM=") {
			got = append(got, kv)
		}
	}
	if !slices.Equal(got, []string{"RUNTREE_TEST_TERM=inner"}) {
		t.Errorf("%q", got)
	}
}
