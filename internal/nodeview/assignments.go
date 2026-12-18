package nodeview

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/nagylzs/runtree/internal/rt"
)

// Assignments returns the lines of the variables or the environment variables of a node (name="value"), sorted by name
func Assignments[V any](values map[string]V) []string {
	lines := make([]string, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		lines = append(lines, fmt.Sprintf(`%s="%v"`, name, values[name]))
	}
	return lines
}

// VarAssignments returns the lines of the variables of a node (name="value"), sorted by name; the ones that are set
// from the command line (runtree --var, --vars-file) are marked. It must be called with the tree locked.
func VarAssignments(n *rt.Node) []string {
	lines := Assignments(n.Calculated.Vars)
	for i, name := range slices.Sorted(maps.Keys(n.Calculated.Vars)) {
		if src, ok := n.Calculated.VarSources[name]; ok && src.CommandLine() {
			lines[i] += " (command line)"
			if src.Prop != rt.VarSourceOption {
				lines[i] = strings.TrimSuffix(lines[i], ")") + ", " + src.Prop + ")"
			}
		}
	}
	return lines
}

// EnvAssignments returns the lines of the environment variables of a node, sorted by name: its envs, and its def_envs,
// marked as defaults (only the runner knows if they are used). A default is left out when the envs of the node have a
// value for it. It must be called with the tree locked.
func EnvAssignments(n *rt.Node) []string {
	c := n.Calculated
	lines := make([]string, 0, len(c.Envs)+len(c.DefEnvs))
	names := slices.AppendSeq(slices.Collect(maps.Keys(c.Envs)), maps.Keys(c.DefEnvs))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if v, ok := c.Envs[name]; ok && (v != "" || c.DefEnvs[name] == "") {
			lines = append(lines, fmt.Sprintf(`%s="%s"`, name, v))
			continue
		}
		lines = append(lines, fmt.Sprintf(`%s="%s" (default, if it is not set)`, name, c.DefEnvs[name]))
	}
	return lines
}
