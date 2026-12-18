package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/rt"
)

const settingsYAML = `
name: shop
deploy:
  branch: release
  workers: 4
  debug: false
  ratio: 0.5
  hosts: [web01, web02]
  released: 2026-12-01
  "a/b": {x: "1"}
systems:
  - {branch: main}
  - {branch: dev, "m~n": {k: v}}
`

func TestLoadVarsFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.yml")
	if err := os.WriteFile(path, []byte(settingsYAML), 0600); err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(jsonPath, []byte(`{"deploy": {"branch": "json", "hosts": ["a"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for option, want := range map[string]map[string]interface{}{
		path + "#/deploy/a~1b":    {"x": "1"},
		path + "#/systems/0":      {"branch": "main"},
		path + "#/systems/1/m~0n": {"k": "v"},
		jsonPath + "#/deploy":     {"branch": "json", "hosts": []interface{}{"a"}},
		jsonPath + "#/deploy/":    nil, // the key ""
	} {
		files, err := loadVarsFiles([]string{option})
		if want == nil {
			if err == nil || !strings.Contains(err.Error(), `/deploy has no ""`) {
				t.Errorf("%s: the error is %v", option, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", option, err)
			continue
		}
		if len(files) != 1 || files[0].Source != option || !reflect.DeepEqual(files[0].Values, want) {
			t.Errorf("%s: the values are %#v", option, files)
		}
	}
	// the values keep their types; a date is a string, as it is written
	if err := os.WriteFile(path, []byte(strings.Replace(settingsYAML, `  "a/b": {x: "1"}`+"\n", "", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := loadVarsFiles([]string{path + "#/deploy"})
	want := map[string]interface{}{"branch": "release", "workers": 4, "debug": false, "ratio": 0.5,
		"hosts": []interface{}{"web01", "web02"}, "released": "2026-12-01"}
	if err != nil || !reflect.DeepEqual(files[0].Values, want) {
		t.Errorf("the values are %#v (%v)", files, err)
	}

	for option, want := range map[string]string{
		path:                     "the value of deploy: it is an object; a variable can be a string, a number, a boolean or a list of strings",
		path + "#deploy":         `the pointer "deploy" has to start with / (e.g. #/deploy)`,
		path + "#/missing":       `the file has no "missing"`,
		path + "#/name":          "/name is a string, expected an object (name: value)",
		path + "#/systems":       "/systems is a list, expected an object (name: value)",
		path + "#/systems/2":     `/systems is a list of 2 items, it has no item "2"`,
		path + "#/name/x":        `/name is a string, it has no "x"`,
		filepath.Join(dir, "no"): "open " + filepath.Join(dir, "no"), // the file is missing
		"#/deploy":               "expected FILE or FILE#POINTER",
		path + "#/systems/1":     `"m~n" is not a valid variable name`,
	} {
		_, err := loadVarsFiles([]string{option})
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "--vars-file") {
			t.Errorf("%s: the error is %v, want %q", option, err, want)
		}
	}
	bad := filepath.Join(dir, "bad.yml")
	_ = os.WriteFile(bad, []byte("my var: 1\n"), 0600)
	if _, err := loadVarsFiles([]string{bad}); err == nil || !strings.Contains(err.Error(), `"my var" is not a valid variable name`) {
		t.Errorf("the error of the name is %v", err)
	}
	_ = os.WriteFile(bad, []byte("a: [1\n"), 0600)
	if _, err := loadVarsFiles([]string{bad}); err == nil || !strings.HasPrefix(err.Error(), "--vars-file "+bad+": ") {
		t.Errorf("the error of the syntax is %v", err)
	}
}

func TestParseVarOptions(t *testing.T) {
	got, err := parseVarOptions([]string{"branch=release", "empty=", "expr=a=b", "my-var= x "})
	want := []rt.VarOption{{Name: "branch", Text: "release"}, {Name: "empty", Text: ""}, {Name: "expr", Text: "a=b"},
		{Name: "my-var", Text: " x "}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the options are %#v (%v)", got, err)
	}
	for _, o := range []string{"branch", "=x", "my var=x", ""} {
		if _, err := parseVarOptions([]string{o}); err == nil ||
			err.Error() != "--var "+o+": expected NAME=VALUE, with the name of a variable" {
			t.Errorf("--var %q: the error is %v", o, err)
		}
	}
}

// LoadTree sets the variables of --vars-file and --var, and warns about the unused ones with --check
func TestLoadTreeVars(t *testing.T) {
	dir := t.TempDir()
	treeFile := filepath.Join(dir, "deploy.rt.yaml")
	source := "tree:\n  def_vars: {branch: main, skip: false}\n  seq:\n" +
		"    - {if: 'not vars.skip', args: [./build.sh, \"{branch}\", \"{name}\"]}\n"
	if err := os.WriteFile(treeFile, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "settings.yml")
	if err := os.WriteFile(settings, []byte("deploy: {branch: release, name: shop, other: 1}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := config.RunArgs{MaxDepth: 30, VarsFile: []string{settings + "#/deploy"}, Var: []string{"branch=hotfix"},
		Check: true}
	tree, _, warnings, err := LoadTree(treeFile, args)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tree.Root.Nodes[0].Calculated.Args, " "); got != "./build.sh hotfix shop" {
		t.Errorf("the args are %q", got)
	}
	if len(warnings) != 1 || !strings.HasSuffix(warnings[0].Message, "#/deploy: the tree does not use the variable other") {
		t.Errorf("the warnings are %v", warnings)
	}
	args.Var = []string{"skip=true"}
	if tree, _, _, err := LoadTree(treeFile, args); err != nil || len(tree.Root.Nodes) != 0 {
		t.Errorf("with skip=true: %v", err) // the only sub-node is left out
	}
	args.Var = []string{"nope=1"}
	if _, _, _, err := LoadTree(treeFile, args); err == nil ||
		!strings.Contains(err.Error(), "--var nope: the root node has no variable nope in its vars or def_vars (it has: branch, skip)") {
		t.Errorf("the error of an unknown variable is %v", err)
	}
	args.Var = []string{"nope"}
	if _, _, _, err := LoadTree(treeFile, args); err == nil || !strings.HasPrefix(err.Error(), "--var nope: expected NAME=VALUE") {
		t.Errorf("the error of a wrong option is %v", err)
	}
}
