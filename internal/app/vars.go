package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nagylzs/runtree/internal/rt"
	"gopkg.in/yaml.v3"
)

// parseVarOptions parses the values of --var: NAME=VALUE
func parseVarOptions(options []string) ([]rt.VarOption, error) {
	var res []rt.VarOption
	for _, o := range options {
		name, value, ok := strings.Cut(o, "=")
		if !ok || !rt.IsVarName(name) {
			return nil, fmt.Errorf("--var %s: expected NAME=VALUE, with the name of a variable", o)
		}
		res = append(res, rt.VarOption{Name: name, Text: value})
	}
	return res, nil
}

// loadVarsFiles loads the files of --vars-file: FILE[#POINTER]. A file is YAML (or JSON), a relative path is relative
// to the current directory. The JSON Pointer (RFC 6901) selects an object inside the file, e.g. #/deploy or
// #/systems/0; without it the top level object is used. The keys of the object are the names of the variables.
func loadVarsFiles(options []string) ([]rt.VarsFile, error) {
	var res []rt.VarsFile
	for _, o := range options {
		fail := func(format string, args ...any) ([]rt.VarsFile, error) {
			return nil, fmt.Errorf("--vars-file %s: %s", o, fmt.Sprintf(format, args...))
		}
		path, pointer, _ := strings.Cut(o, "#")
		if path == "" {
			return fail("expected FILE or FILE#POINTER")
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("--vars-file: %w", err)
		}
		var node yaml.Node
		if err := yaml.Unmarshal(content, &node); err != nil {
			return fail("%s", strings.TrimPrefix(err.Error(), "yaml: "))
		}
		doc := yamlValue(&node)
		selected, err := jsonPointer(doc, pointer)
		if err != nil {
			return fail("%s", err)
		}
		keys, values, ok := objectValues(selected)
		if !ok {
			what := "the file"
			if pointer != "" {
				what = pointer
			}
			return fail("%s is %s, expected an object (name: value)", what, describeYAML(selected))
		}
		file := rt.VarsFile{Source: o, Values: make(map[string]interface{}, len(keys))}
		for i, key := range keys {
			if !rt.IsVarName(key) {
				return fail("%q is not a valid variable name", key)
			}
			if err := rt.CheckVarsFileValue(values[i]); err != nil {
				return fail("the value of %s: %s", key, err)
			}
			file.Values[key] = values[i]
		}
		res = append(res, file)
	}
	return res, nil
}

// yamlObject is an object of a YAML document, with its keys as they are written
type yamlObject struct {
	keys   []string
	values []interface{}
}

// yamlValue returns the value of a YAML node: nil, a boolean, a number, a string, a []interface{} or a yamlObject. A
// date without quotes is a string (and not a time), as it is written.
func yamlValue(n *yaml.Node) interface{} {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil
		}
		return yamlValue(n.Content[0])
	case yaml.AliasNode:
		return yamlValue(n.Alias)
	case yaml.SequenceNode:
		items := make([]interface{}, len(n.Content))
		for i, c := range n.Content {
			items[i] = yamlValue(c)
		}
		return items
	case yaml.MappingNode:
		var o yamlObject
		for i := 0; i+1 < len(n.Content); i += 2 {
			o.keys = append(o.keys, n.Content[i].Value)
			o.values = append(o.values, yamlValue(n.Content[i+1]))
		}
		return o
	case yaml.ScalarNode:
		if n.ShortTag() == "!!timestamp" {
			return n.Value
		}
		var v interface{}
		if err := n.Decode(&v); err != nil {
			return n.Value
		}
		return v
	}
	return nil
}

// objectValues returns the keys and the values of a YAML object
func objectValues(v interface{}) ([]string, []interface{}, bool) {
	o, ok := v.(yamlObject)
	return o.keys, o.values, ok
}

// jsonPointer returns the value that a JSON Pointer (RFC 6901) selects in a YAML document: "" is the document,
// /deploy a key of an object, /systems/0 an item of a list; ~1 is a / and ~0 is a ~ in a key
func jsonPointer(doc interface{}, pointer string) (interface{}, error) {
	if pointer == "" {
		return doc, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("the pointer %q has to start with / (e.g. #/deploy)", pointer)
	}
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	current, at := doc, ""
	for _, token := range strings.Split(pointer[1:], "/") {
		key := unescape.Replace(token)
		where := at
		if where == "" {
			where = "the file"
		}
		switch tv := current.(type) {
		case []interface{}:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(tv) || (len(key) > 1 && key[0] == '0') {
				return nil, fmt.Errorf("%s is a list of %d items, it has no item %q", where, len(tv), key)
			}
			current = tv[i]
		default:
			keys, values, ok := objectValues(current)
			if !ok {
				return nil, fmt.Errorf("%s is %s, it has no %q", where, describeYAML(current), key)
			}
			found := false
			for i, k := range keys {
				if k == key {
					current, found = values[i], true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("%s has no %q", where, key)
			}
		}
		at += "/" + token
	}
	return current, nil
}

// describeYAML describes the type of a YAML value, for the messages
func describeYAML(v interface{}) string {
	switch v.(type) {
	case nil:
		return "empty (null)"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case []interface{}:
		return "a list"
	case yamlObject:
		return "an object"
	}
	return "a number"
}
