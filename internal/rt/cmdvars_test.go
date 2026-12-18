package rt

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// cmdVarsTree loads a tree with the variables of the command line; it returns the error and the warnings too
func cmdVarsTree(t *testing.T, source string, setup func(s *Sources)) (*Tree, ParseErrors, error) {
	t.Helper()
	fn := filepath.Join(t.TempDir(), "tree.yaml")
	if err := os.WriteFile(fn, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	sources := NewSources()
	setup(sources)
	_, filename, err := AddTree(fn, sources)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ParseToDom(sources, filename, 30)
	return tree, sources.Warnings(), err
}

const cmdVarsSource = `
tree:
  id: root
  vars:
    target: "{branch}@{host}"
    systems: [shop]
    port: 8080
  def_vars:
    branch: main
    host: web01
    skip_os_upgrade: false
    version: "1.0"
    workers: !expr 2 * 2
  seq:
    - id: os
      if: 'not vars.skip_os_upgrade'
      args: [./os-upgrade.sh]
    - {id: build, args: [./build.sh, "{branch}", "{target}", "{version}"]}
    - id: sub
      vars: {branch: fixed}
      seq:
        - {id: inner, args: [echo, "{branch}", "{host}"]}
`

// --var sets a variable of the root node: it wins over its vars and def_vars, the other values of the root see it,
// and the sub-nodes can still override it. The type follows the value in the tree.
func TestVarOptions(t *testing.T) {
	tree, _, err := cmdVarsTree(t, cmdVarsSource, func(s *Sources) {
		s.Vars = []VarOption{{"branch", "old"}, {"branch", "release"}, {"skip_os_upgrade", "true"},
			{"version", "1.10"}, {"systems", "[shop, blog]"}, {"port", "9090"}, {"host", "{branch}"},
			{"workers", "8"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ids(tree.Root.Nodes), " "); got != "build sub" {
		t.Errorf("the sub-nodes are %q: the node of the condition is in the tree", got)
	}
	vars := tree.Root.Calculated.Vars
	want := map[string]interface{}{"branch": "release", "skip_os_upgrade": true, "version": "1.10",
		"systems": []interface{}{"shop", "blog"}, "port": 9090, "host": "{branch}", "target": "release@{branch}",
		"workers": 8}
	if !reflect.DeepEqual(vars, want) {
		t.Errorf("the variables of the root are\n%#v\nwant\n%#v", vars, want)
	}
	if got := strings.Join(tree.NodeById["build"].Calculated.Args, " "); got != "./build.sh release release@{branch} 1.10" {
		t.Errorf("the args of build are %q", got)
	}
	// a sub-node that sets the name overrides it
	if got := strings.Join(tree.NodeById["inner"].Calculated.Args, " "); got != "echo fixed {branch}" {
		t.Errorf("the args of inner are %q", got)
	}
	// where the values are set
	build, inner := tree.NodeById["build"].Calculated.VarSources, tree.NodeById["inner"].Calculated.VarSources
	if src := build["branch"]; src.Prop != "--var" || !src.CommandLine() || src.Node != tree.Root {
		t.Errorf("the source of branch in build is %+v", src)
	}
	if src := build["target"]; src.Prop != "vars" || src.CommandLine() {
		t.Errorf("the source of target is %+v", src)
	}
	if src := inner["branch"]; src.Prop != "vars" || src.Node.Id != "sub" {
		t.Errorf("the source of branch in inner is %+v", src)
	}
	var names []string
	for _, v := range tree.CommandLineVars() {
		names = append(names, v.Name+"="+strings.TrimSpace(strings.ReplaceAll(sprintf("%v %s", v.Value, v.Source), "\n", " ")))
	}
	if got, want := strings.Join(names, "; "), "branch=release --var; host={branch} --var; port=9090 --var; "+
		"skip_os_upgrade=true --var; systems=[shop blog] --var; version=1.10 --var; workers=8 --var"; got != want {
		t.Errorf("the variables of the command line are\n%s\nwant\n%s", got, want)
	}
}

func TestVarOptionErrors(t *testing.T) {
	for _, c := range []struct{ name, value, want string }{
		{"brnch", "x", "--var brnch: the root node has no variable brnch in its vars or def_vars (it has: branch, " +
			"host, port, skip_os_upgrade, systems, target, version, workers)"},
		{"skip_os_upgrade", "maybe", "--var skip_os_upgrade=maybe: the variable is a boolean in the tree, expected " +
			"true or false"},
		{"port", "http", "--var port=http: the variable is a number in the tree, expected a number"},
		{"systems", "shop", "--var systems=shop: the variable is a list in the tree, expected a list (e.g. [shop, blog])"},
		{"systems", "[1, 2]", "--var systems=[1, 2]: item 1 of the list is a number, expected a string"},
	} {
		_, _, err := cmdVarsTree(t, cmdVarsSource, func(s *Sources) { s.Vars = []VarOption{{c.name, c.value}} })
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("--var %s=%s: the error is %v, want %q", c.name, c.value, err, c.want)
		}
		// at the variable in the tree file, when it is there
		if err != nil && c.name != "brnch" && !strings.Contains(err.Error(), "tree.yaml:") {
			t.Errorf("--var %s=%s: the error has no position: %v", c.name, c.value, err)
		}
	}
	// the words of the booleans, and the value of an expression in quotes is a string
	tree, _, err := cmdVarsTree(t, cmdVarsSource, func(s *Sources) {
		s.Vars = []VarOption{{"skip_os_upgrade", "yes"}, {"workers", `"1.10"`}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := tree.Root.Calculated.Vars; v["skip_os_upgrade"] != true || v["workers"] != "1.10" {
		t.Errorf("the variables are %#v", v)
	}
}

// The variables of a vars file do not have to be in the root block; a later file wins, and --var wins over the files
func TestVarsFiles(t *testing.T) {
	tree, warnings, err := cmdVarsTree(t, cmdVarsSource+`
other:
  if: 'vars.kind == "uat" or vars["region"] == "eu"'
  ifeq: {tier: gold}
  for_vars: {shard: shards}
  args: [echo, "{owner}"]
`, func(s *Sources) {
		s.VarsFiles = []VarsFile{
			{Source: "settings.yml#/deploy", Values: map[string]interface{}{"branch": "from-file", "host": "db01",
				"extra": "{host}", "port": 1, "kind": "uat", "region": "eu", "tier": "gold", "owner": "me",
				"shards": []interface{}{"a"}, "unused": "x", "systems": []interface{}{"blog"}}},
			{Source: "local.yml", Values: map[string]interface{}{"host": "db02", "typo_name": true}},
		}
		s.Vars = []VarOption{{"port", "7"}, {"extra", "yes"}}
		s.WarnUnusedVars = true
	})
	if err != nil {
		t.Fatal(err)
	}
	vars := tree.Root.Calculated.Vars
	for name, want := range map[string]interface{}{"branch": "from-file", "host": "db02", "extra": "yes", "port": 7,
		"target": "from-file@db02", "unused": "x", "typo_name": true, "systems": []interface{}{"blog"}} {
		if !reflect.DeepEqual(vars[name], want) {
			t.Errorf("%s is %#v, want %#v", name, vars[name], want)
		}
	}
	sources := tree.Root.Calculated.VarSources
	for name, want := range map[string]string{"branch": "--vars-file settings.yml#/deploy", "host": "--vars-file local.yml",
		"port": "--var", "extra": "--var", "target": "vars", "version": "def_vars"} {
		if got := sources[name]; got.Prop != want || got.CommandLine() != strings.HasPrefix(want, "--") {
			t.Errorf("the source of %s is %q, want %q", name, got.Prop, want)
		}
	}
	// the names that no loaded file uses, and that are not in the root block
	var got []string
	for _, w := range warnings {
		got = append(got, w.Message)
	}
	want := []string{"--vars-file settings.yml#/deploy: the tree does not use the variable extra",
		"--vars-file settings.yml#/deploy: the tree does not use the variable unused",
		"--vars-file local.yml: the tree does not use the variable typo_name"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the warnings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, w := range warnings {
		if w.Code != CodeUnusedVariable || !w.Warning || w.Pos.Line == 0 {
			t.Errorf("the warning is %+v", w)
		}
	}
	// only with --check
	_, warnings, err = cmdVarsTree(t, cmdVarsSource, func(s *Sources) {
		s.VarsFiles = []VarsFile{{Source: "local.yml", Values: map[string]interface{}{"typo_name": true}}}
	})
	if err != nil || len(warnings) != 0 {
		t.Errorf("without --check: %v, %v", err, warnings)
	}
	// the type of --var follows the value of the file for a name that is not in the tree
	_, _, err = cmdVarsTree(t, cmdVarsSource, func(s *Sources) {
		s.VarsFiles = []VarsFile{{Source: "local.yml", Values: map[string]interface{}{"count": 3}}}
		s.Vars = []VarOption{{"count", "many"}}
	})
	if want := "--var count=many: the variable is a number in the tree, expected a number (its value in --vars-file " +
		"local.yml)"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %q", err, want)
	}
}

func TestCheckVarsFileValue(t *testing.T) {
	for _, v := range []interface{}{"x", 1, 1.5, true, []interface{}{"a", "b"}, []interface{}{}} {
		if err := CheckVarsFileValue(v); err != nil {
			t.Errorf("%#v: %v", v, err)
		}
	}
	for v, want := range map[string]interface{}{
		"it is empty (null); a variable can be a string, a number, a boolean or a list of strings": nil,
		"it is an object; a variable can be a string, a number, a boolean or a list of strings":    map[string]interface{}{"a": 1},
		"item 2 of the list is a number, expected a string":                                        []interface{}{"a", 2},
	} {
		if err := CheckVarsFileValue(want); err == nil || err.Error() != v {
			t.Errorf("%#v: the error is %v, want %q", want, err, v)
		}
	}
}
