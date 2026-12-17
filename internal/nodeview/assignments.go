package nodeview

import (
	"fmt"
	"maps"
	"slices"
)

// Assignments returns the lines of the variables or the environment variables of a node (name="value"), sorted by name
func Assignments[V any](values map[string]V) []string {
	lines := make([]string, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		lines = append(lines, fmt.Sprintf(`%s="%v"`, name, values[name]))
	}
	return lines
}
