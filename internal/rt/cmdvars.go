package rt

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Variables from outside: runtree --var NAME=VALUE and --vars-file FILE set variables of the root node, see
// Sources.Vars and Sources.VarsFiles. They replace the values in the vars and def_vars of the root node before the
// variables are calculated, so the other values of the root see them, and the sub-nodes can still override them. A
// value from outside is used as it is: {name} is not substituted in it.

// VarOption is a variable of the command line (--var NAME=VALUE): Text is the value as it was given, its type follows
// the value of the variable in the tree
type VarOption struct {
	Name string
	Text string
}

// VarsFile has the variables of a file (--vars-file FILE[#POINTER])
type VarsFile struct {
	Source string                 // the option value, for the messages: settings.yml#/deploy
	Values map[string]interface{} // strings, numbers, booleans and lists of strings (see CheckVarsFileValue)
}

// The properties that tell where a variable of the command line is set, in VarSource.Prop
const (
	VarSourceOption = "--var"
	VarSourceFile   = "--vars-file"
)

// CommandLineVar is a variable of the root node that is set from the command line
type CommandLineVar struct {
	Name   string
	Value  interface{} // the calculated value
	Source string      // "--var", or "--vars-file settings.yml#/deploy"
}

// CommandLine tells if the variable is set from the command line (--var or --vars-file)
func (s VarSource) CommandLine() bool {
	return s.Prop == VarSourceOption || strings.HasPrefix(s.Prop, VarSourceFile)
}

// CommandLineVars returns the variables of the root node that are set from the command line, sorted by name
func (t *Tree) CommandLineVars() []CommandLineVar {
	if t.Root == nil {
		return nil
	}
	var res []CommandLineVar
	for _, name := range slices.Sorted(maps.Keys(t.Root.cmdVars)) {
		res = append(res, CommandLineVar{Name: name, Value: t.Root.Calculated.Vars[name], Source: t.Root.cmdVars[name]})
	}
	return res
}

// CheckVarsFileValue tells if a value of a vars file can be the value of a variable: a string, a number, a boolean,
// or a list of strings
func CheckVarsFileValue(v interface{}) error {
	switch tv := v.(type) {
	case string, bool, int, int64, uint64, float64:
		return nil
	case []interface{}:
		for i, item := range tv {
			if _, ok := item.(string); !ok {
				return fmt.Errorf("item %d of the list is %s, expected a string", i+1, describeValue(item))
			}
		}
		return nil
	}
	what := "an object"
	switch v.(type) {
	case nil, bool, string, []interface{}, Expression:
		what = describeValue(v)
	}
	return fmt.Errorf("it is %s; a variable can be a string, a number, a boolean or a list of strings", what)
}

// applyCommandLineVars sets the variables of the command line in the vars and def_vars of the root node (they are
// loaded already). The errors are returned: an unknown name of --var, or a value of another type.
func (n *Node) applyCommandLineVars(sources *Sources) []error {
	if len(sources.Vars) == 0 && len(sources.VarsFiles) == 0 {
		return nil
	}
	var errs []error
	set := func(name string, value interface{}, source string) {
		if _, def := n.Parsed.DefVars[name]; def {
			n.Parsed.DefVars[name] = value
		} else {
			if n.Parsed.Vars == nil {
				n.Parsed.Vars = make(map[string]interface{})
			}
			n.Parsed.Vars[name] = value
		}
		if n.cmdVars == nil {
			n.cmdVars = make(map[string]string)
		}
		n.cmdVars[name] = source
	}
	inRoot := make(map[string]bool) // the variables of the root node in the tree file
	for _, block := range []map[string]interface{}{n.Parsed.Vars, n.Parsed.DefVars} {
		for name := range block {
			inRoot[name] = true
		}
	}
	// a later file wins; the names do not have to be in the root block
	for _, f := range sources.VarsFiles {
		for _, name := range slices.Sorted(maps.Keys(f.Values)) {
			set(name, rawValue(f.Values[name]), VarSourceFile+" "+f.Source)
		}
	}
	// --var wins over every file, the last one wins for a name
	for _, o := range sources.Vars {
		current, prop := n.Parsed.Vars[o.Name], "vars"
		if _, ok := n.Parsed.Vars[o.Name]; !ok {
			var def bool
			if current, def = n.Parsed.DefVars[o.Name]; !def {
				errs = append(errs, fmt.Errorf("--var %s: the root node has no variable %s in its vars or def_vars%s",
					o.Name, o.Name, knownVarsHint(inRoot)))
				continue
			}
			prop = "def_vars"
		}
		value, err := varOptionValue(o.Text, current)
		if err != nil {
			msg := fmt.Sprintf("--var %s=%s: %s", o.Name, o.Text, err)
			if source, fromCmd := n.cmdVars[o.Name]; fromCmd && source != VarSourceOption && !inRoot[o.Name] {
				errs = append(errs, fmt.Errorf("%s (its value in %s)", msg, source)) // it is not in the tree file
			} else {
				errs = append(errs, &propertyError{name: prop, key: o.Name, item: -1, msg: msg})
			}
			continue
		}
		set(o.Name, value, VarSourceOption)
	}
	return errs
}

// knownVarsHint lists the variables of the root node, that --var can set
func knownVarsHint(inRoot map[string]bool) string {
	if len(inRoot) == 0 {
		return " (it has none)"
	}
	return " (it has: " + strings.Join(slices.Sorted(maps.Keys(inRoot)), ", ") + ")"
}

// rawValue returns a value from outside as a value of the source: its strings are not substituted (like !raw)
func rawValue(v interface{}) interface{} {
	switch tv := v.(type) {
	case string:
		return strings.ReplaceAll(tv, StartTag, rawStartTag)
	case []interface{}:
		items := make([]interface{}, len(tv))
		for i, item := range tv {
			items[i] = rawValue(item)
		}
		return items
	}
	return v
}

// varOptionValue returns the value of --var NAME=text for a variable whose value in the tree is current. The type
// follows the value in the tree: for a string the text is used as it is; for a boolean, a number or a list the text is
// read as YAML, and it has to be of the same type. The type of an expression is not known: the text is read as YAML
// when it is a boolean, a number or a list of strings, and it is used as it is otherwise.
func varOptionValue(text string, current interface{}) (interface{}, error) {
	switch current.(type) {
	case nil, string:
		return rawValue(text), nil
	case map[interface{}]interface{}, map[string]interface{}:
		return nil, fmt.Errorf("the variable is an object in the tree, it cannot be set from the command line")
	}
	var parsed interface{}
	yamlErr := yaml.Unmarshal([]byte(text), &parsed)
	switch current.(type) {
	case bool:
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "true", "yes", "on", "1":
			return true, nil
		case "false", "no", "off", "0":
			return false, nil
		}
		return nil, fmt.Errorf("the variable is a boolean in the tree, expected true or false")
	case int, int64, uint64, float64:
		switch parsed.(type) {
		case int, int64, uint64, float64:
			if yamlErr == nil {
				return parsed, nil
			}
		}
		return nil, fmt.Errorf("the variable is a number in the tree, expected a number")
	case []interface{}:
		l, ok := parsed.([]interface{})
		if yamlErr != nil || !ok {
			return nil, fmt.Errorf("the variable is a list in the tree, expected a list (e.g. [shop, blog])")
		}
		if err := CheckVarsFileValue(l); err != nil {
			return nil, err
		}
		return rawValue(l), nil
	case Expression:
		if yamlErr == nil {
			switch tv := parsed.(type) {
			case bool, int, int64, uint64, float64:
				return parsed, nil
			case string:
				return rawValue(tv), nil // e.g. "1.10" in quotes
			case []interface{}:
				if CheckVarsFileValue(tv) == nil {
					return rawValue(tv), nil
				}
			}
		}
		return rawValue(text), nil
	}
	return nil, fmt.Errorf("the variable is %s in the tree, it cannot be set from the command line", describeValue(current))
}

// warnUnusedVars warns about the variables of the vars files that the tree never uses (runtree --check): a settings
// file can have more keys than a tree uses, but a typo is silent otherwise. A name is used when it is in the vars or
// def_vars of the root node, or when a loaded file refers to it: {name}, vars.name or vars["name"] in an expression,
// a key of ifeq or ifneq, or a list name in for_vars.
func (t *Tree) warnUnusedVars(sources *Sources, root map[interface{}]interface{}) {
	if !sources.WarnUnusedVars || len(sources.VarsFiles) == 0 || t.Root == nil {
		return
	}
	var texts []string
	names := make(map[string]bool)
	var walk func(v interface{}, prop string)
	walk = func(v interface{}, prop string) {
		switch tv := v.(type) {
		case string:
			texts = append(texts, tv)
			if prop == "for_vars" {
				names[tv] = true
			}
		case Expression:
			texts = append(texts, string(tv))
		case []interface{}:
			for _, item := range tv {
				walk(item, "")
			}
		case map[interface{}]interface{}:
			for k, item := range tv {
				ks, _ := k.(string)
				switch prop {
				case "ifeq", "ifneq":
					names[ks] = true
					walk(item, "")
				case "for_vars":
					walk(item, "for_vars")
				default:
					walk(item, ks)
				}
			}
		case map[string]interface{}: // the top level objects of a file
			for _, item := range tv {
				walk(item, "")
			}
		}
	}
	for _, file := range sources.Files {
		walk(file, "")
	}
	rootVars := func(name string) bool {
		rawVars, _ := root["vars"].(map[interface{}]interface{})
		rawDefs, _ := root["def_vars"].(map[interface{}]interface{})
		_, inVars := rawVars[name]
		_, inDefs := rawDefs[name]
		return inVars || inDefs
	}
	used := func(name string) bool {
		if names[name] || rootVars(name) {
			return true
		}
		re := regexp.MustCompile(`\bvars\s*(\.\s*` + regexp.QuoteMeta(name) + `\b|\[\s*["']` + regexp.QuoteMeta(name) +
			`["']\s*\])`)
		ref := StartTag + name + EndTag
		for _, text := range texts {
			if strings.Contains(text, ref) || re.MatchString(text) {
				return true
			}
		}
		return false
	}
	for _, f := range sources.VarsFiles {
		for _, name := range slices.Sorted(maps.Keys(f.Values)) {
			if !used(name) {
				sources.warn(&ParseError{Pos: sources.MapPos(root), Node: nodePath(t.Root), Code: CodeUnusedVariable,
					Message: fmt.Sprintf("%s %s: the tree does not use the variable %s", VarSourceFile, f.Source, name)})
			}
		}
	}
}
