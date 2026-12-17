package rt

import (
	"fmt"
	"os"
	"testing"
)

// The runner sets a default environment variable when it is missing or empty in the environment of the process
func TestDefEnvsOfProcesses(t *testing.T) {
	skipOnWindows(t, "needs sh")
	t.Setenv("RT_TEST_SET", "mine")
	t.Setenv("RT_TEST_EMPTY", "")
	_ = os.Unsetenv("RT_TEST_MISSING")
	for name, address := range map[string]string{"local": "local", "tcp": startTestRunner(t)} {
		for _, tc := range []struct{ props, want string }{
			{"", "[mine] [def] [def]"},
			{"envs: {RT_TEST_SET: tree, RT_TEST_EMPTY: tree}", "[tree] [tree] [def]"},
			{`envs: {RT_TEST_SET: ""}`, "[def] [def] [def]"}, // the empty value of the tree wins, so the default is used
			{"system_envs: false", "[def] [def] [def]"},
			{"inherit_envs: false", "[mine] [] []"},
		} {
			tree := loadTestTree(t, fmt.Sprintf(`
tree:
  runner: %q
  def_envs: {RT_TEST_SET: def, RT_TEST_EMPTY: def, RT_TEST_MISSING: def}
  seq:
    - id: a
      %s
      args: [/bin/sh, -c, 'echo "[$RT_TEST_SET] [$RT_TEST_EMPTY] [$RT_TEST_MISSING]"']
`, address, tc.props))
			tree.SetTerminalHelper(&ptyTerminalHelper{})
			recorder := &testRecorder{}
			tree.SetOutputRecorder(recorder)
			n := tree.NodeById["a"]
			tree.Lock("TestDefEnvsOfProcesses")
			_, err := n.PerformOp(OpRun, true, false, true, nil)
			tree.UnLock()
			if err != nil {
				t.Fatal(err)
			}
			waitFinished(t, n)
			t.Logf("%s, %q", name, tc.props)
			recorder.check(t, "a 1", tc.want+"\r\n")
		}
	}
}
