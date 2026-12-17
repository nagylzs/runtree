package rt

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const exprTree = `
tree:
  id: root
  vars:
    kind: uat
    my-host: web01
    sites: [shop, blog]
    port: 8080
    force: true
    branch: !expr 'vars.kind == "dev" ? "master" : vars.kind'
    chain: !expr 'map(vars.live, # + ".sh") | join(" && ")'
    live: !expr 'map(vars.sites, # + "-" + vars.branch)'
    all: [first, !expr vars.live, !expr '"last"', "{kind}"]
    text: "on {branch}"
  envs:
    STAGE: !expr vars.kind + "-stage"
    LITERAL: "{kind}"
  seq:
    - id: strings
      title: !expr '"deploy " + vars["my-host"]'
      description: !expr '"{kind} is not replaced: " + envs.STAGE'
      cwd: !expr tree.dir + "/work"
      runner: !expr '"local"'
      args_prefix: !expr '["ssh", vars["my-host"]]'
      args: [run, !expr 'vars.force ? ["--force", "-v"] : []', !expr '"port " + string(vars.port)', "{text}"]
      envs: {OWN: !expr 'envs.STAGE + "!"'}
      xlocks: !expr vars.live
      provides: [!expr '"done-" + vars.kind', other]
    - id: numbers
      max_proc: !expr len(vars.sites)
      timeout: !expr 'vars.kind == "uat" ? "30m" : "1h"'
      success_exit_codes: [0, !expr 'vars.port - 8000']
      on_error: !expr '"paused"'
      status: !expr 'vars.kind == "uat" ? "frozen" : "waiting"'
      expanded: !expr vars.force
      system_envs: !expr not vars.force
      seq:
        - for_vars:
            site: !expr vars.live
            n: [!expr 'map(1..2, string(#))', "3"]
          par:
            - args: [echo, "{site} {n}"]
    - id: own
      vars:
        kind: !expr vars.kind + "-2"
        missing: !expr '"missing" in vars ? vars.missing : "default"'
        other: !expr vars.nothing ?? "nothing"
      args: !expr '[vars.kind, vars.missing, vars.other]'
`

func TestExpressions(t *testing.T) {
	tree := loadTestTree(t, exprTree)
	root := tree.Root.Calculated
	for name, want := range map[string]string{
		"branch": "uat", "live": "[shop-uat blog-uat]", "chain": "shop-uat.sh && blog-uat.sh",
		"all": "[first shop-uat blog-uat last uat]", "text": "on uat", "force": "true", "port": "8080",
	} {
		if got := fmt.Sprint(root.Vars[name]); got != want {
			t.Errorf("vars.%s is %s, want %s", name, got, want)
		}
	}
	if root.Envs["STAGE"] != "uat-stage" || root.Envs["LITERAL"] != "uat" {
		t.Errorf("envs: %v", root.Envs)
	}

	n := tree.NodeById["strings"]
	c := n.Calculated
	for _, tc := range []struct{ name, got, want string }{
		{"title", c.Title, "deploy web01"},
		{"description", c.Description, "{kind} is not replaced: uat-stage"},
		{"cwd", c.CWD, tree.dir + "/work"},
		{"runner", c.Runner, "local"},
		{"args", strings.Join(c.Args, "|"), "ssh|web01|run|--force|-v|port 8080|on uat"},
		{"envs", c.Envs["OWN"], "uat-stage!"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s is %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if !filepath.IsAbs(tree.dir) {
		t.Errorf("tree.dir is %q", tree.dir)
	}
	if c.XLocks.Size() != 2 || !c.XLocks.Contains("blog-uat") || !c.Provides.Contains("done-uat") {
		t.Errorf("xlocks %v, provides %v", c.XLocks.List(), c.Provides.List())
	}

	n = tree.NodeById["numbers"]
	if n.MaxProc != 2 || n.Timeout != 30*time.Minute || !slices.Equal(n.SuccessExitCodes, []int{0, 80}) ||
		n.OnError.Status != StatusPaused || n.Status != StatusFrozen || !n.frozenGate || !n.Expanded || n.SystemEnvs {
		t.Errorf("max_proc %d, timeout %s, codes %v, on_error %v, status %s, expanded %v, system_envs %v", n.MaxProc,
			n.Timeout, n.SuccessExitCodes, n.OnError, StatusName(n.Status), n.Expanded, n.SystemEnvs)
	}
	var loop []string
	for _, sub := range n.Nodes[0].Nodes {
		loop = append(loop, sub.Calculated.Args[1])
		if sub.MaxProc != 2 || sub.Timeout != 30*time.Minute || sub.Status != StatusFrozen {
			t.Errorf("%s does not inherit the results", sub.Calculated.Args[1])
		}
	}
	if got := strings.Join(loop, ", "); got != "shop-uat 1, shop-uat 2, shop-uat 3, blog-uat 1, blog-uat 2, blog-uat 3" {
		t.Errorf("for_vars: %s", got)
	}
	if got := strings.Join(tree.NodeById["own"].Calculated.Args, "|"); got != "uat-2|default|nothing" {
		t.Errorf("own: %s", got)
	}
}

// titlesOf returns the titles of the nodes of the tree, without the root
func titlesOf(tree *Tree) string {
	var res []string
	for _, n := range tree.Nodes[1:] {
		res = append(res, n.Calculated.Title)
	}
	return strings.Join(res, " ")
}

func TestIf(t *testing.T) {
	tree := loadTestTree(t, `
tree:
  vars: {kind: uat, force: false}
  envs: {STAGE: test}
  seq:
    - {title: in, if: 'vars.kind in ["uat", "prod"]', args: [a]}
    - {title: notin, if: 'vars.kind not in ["uat", "prod"]', args: [a]}
    - title: plain
      if: vars.kind == "uat" and not vars.force # a comment
      args: [a]
    - {title: "true", if: true, args: [a]}
    - {title: "false", if: false, args: [a]}
    - {title: tagged, if: !expr vars.kind != "uat", args: [a]}
    - {title: optional, if: '(vars.name ?? "") != ""', args: [a]}
    - {title: known, if: '"kind" in vars', args: [a]}
    - {title: both, if: 'vars.kind == "uat"', ifeq: {kind: prod}, args: [a]}
    # it is not calculated when ifeq leaves the node out already
    - {title: first, if: 'vars.unknown == "uat"', ifeq: {kind: prod}, args: [a]}
    - title: own
      vars: {own: "1"}
      if: vars.own == "1" && envs.STAGE == "test"
      args: [a]
`)
	if got := titlesOf(tree); got != "in plain true known own" {
		t.Errorf("the nodes are %q", got)
	}
}

// When the single object that a node includes is left out, then the node that it would replace is left out too
func TestIfOfIncludedObject(t *testing.T) {
	for _, cond := range []string{"ifeq: {kind: prod}", `if: vars.kind == "prod"`} {
		tree := loadTestTree(t, fmt.Sprintf(`
tree:
  vars: {kind: uat}
  seq:
    - {title: before, args: [a]}
    - {title: run, include: run}
    - {title: group, include: group}
    - {title: chain, include: chain}
    - {title: two, include: [run, kept]}
    - {title: after, args: [a]}
run:
  %[1]s
  args: [a]
group:
  %[1]s
  seq: [[a], [b]]
chain:
  include: run
kept: {title: kept, args: [a]}
`, cond))
		if got := titlesOf(tree); got != "before two kept after" {
			t.Errorf("%s: the nodes are %q", cond, got)
		}
		for i, n := range tree.Nodes {
			if n == nil || int(n.Calculated.Idx) != i {
				t.Errorf("%s: wrong index at %d", cond, i)
			}
		}
	}
}

func TestRootLeftOut(t *testing.T) {
	for _, src := range []string{
		"tree:\n  if: false\n  args: [a]\n",
		"tree:\n  ifeq: {a: b}\n  args: [a]\n",
		"tree:\n  include: x\nx:\n  if: false\n  args: [a]\n",
	} {
		_, err := parseTestTree(t, src)
		if err == nil || !strings.Contains(err.Error(), "the tree is empty: the root node is left out by a condition") {
			t.Errorf("%q: the error is %v", src, err)
		}
	}
}

// The errors of the expressions, with the position of the problem in the file
func TestExpressionErrors(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		// unknown names
		{`title: !expr vars.knid`, ":4:18: unknown variable vars.knid"},
		{`title: !expr 'vars.kind + vars["my-hots"]'`, `:4:31: unknown variable vars["my-hots"]`},
		{`title: !expr envs.HOME`, ":4:18: unknown environment variable envs.HOME (the tree does not set it; the " +
			"environment of the runner cannot be used in expressions)"},
		{`title: !expr envs.DEF`, ":4:18: unknown environment variable envs.DEF (def_envs cannot be used"},
		{`if: 'envs.OWN == "x"'`, ":4:10: unknown environment variable envs.OWN (only the inherited envs can be used in if"},
		{`title: !expr kind`, ":4:18: unknown name kind (a variable is vars.kind, a text has to be in quotes)"},
		{`title: !expr foo(1)`, ":4:18: unknown function foo"},
		{`title: !expr string(now())`, ":4:25: unknown function now"},
		{`title: !expr tree.file`, ":4:18: unknown name tree.file (there is only tree.dir)"},
		{`title: !expr vars`, `:4:18: vars can only be used with a name after it, e.g. vars["name"]`},
		{`title: !expr 'vars["ki" + "nd"]'`, `:4:29: the name in vars[...] must be a constant`},
		{`title: !expr '("ki" + "nd") in vars ? "a" : "b"'`, `the name before "in vars" must be a constant`},
		{`title: !expr 'vars.kind + '' '' + vars.knid'`, ":4:39: unknown variable vars.knid"},
		// syntax
		{`title: !expr vars.kind +`, ":4:28: invalid expression: unexpected token EOF"},
		{`title: !expr map(vars.sites, # + "-prod")`, `(in YAML, a # after a space starts a comment: put the ` +
			`expression in single quotes)`},
		{`title: !expr vars.kind == "dev" ? "a" : "b"`, "(an expression with a colon has to be in single quotes)"},
		{`title: !expr`, ":4:12: the expression is empty"},
		{`if: ""`, ":4:9: the expression is empty"},
		{`title: !expr [a]`, ":4:12: the value of !expr must be a string (put the expression in single quotes)"},
		// the types of the results
		{`title: !expr vars.port`, ":4:12: the result of the expression is a number, expected a string (string(...) " +
			"converts it)"},
		{`title: !expr vars.sites`, ":4:12: the result of the expression is a list, expected a string"},
		{`title: !expr vars.none ?? nil`, ":4:12: the result of the expression is empty (null), expected a string"},
		{`if: vars.kind`, ":4:9: the result of the expression is a string, expected true or false"},
		{`if: 1`, ":4:9: invalid if: it is a number, expected an expression"},
		{`xlocks: !expr vars.kind`, ":4:13: the result of the expression is a string, expected a list of strings"},
		{`xlocks: [a, !expr vars.port]`, ":4:17: the result of the expression is a number, expected a string"},
		{`xlocks: !expr '[vars.port]'`, "item 1 of the result of the expression is a number, expected a string"},
		{`max_proc: !expr vars.kind`, ":4:15: invalid max_proc: it is a string, expected an integer"},
		{`status: !expr vars.kind`, `:4:13: invalid status: "uat" (it can only be waiting or frozen)`},
		{`vars: {x: !expr '{"a": 1}'}`, ":4:15: the result of the expression is an object, expected a string, a number, " +
			"a boolean or a list of these"},
		{`vars: {x: {y: !expr '1'}}`, "an expression cannot be used inside an object"},
		{`vars: {x: !expr vars.y, y: !expr vars.x}`, "the variables refer to each other: x → y → x"},
		{`title: !expr vars.kind + vars.port`, ":4:28: cannot calculate the expression: invalid operation: string + int"},
		// where it cannot be used
		{`id: !expr vars.kind`, ":4:9: invalid id: it is an expression (!expr), that cannot be used here, expected a string"},
		{`inherit_vars: !expr 'true'`, "invalid inherit_vars: it is an expression (!expr), that cannot be used here"},
		{`!expr title: x`, "!expr can only be used for values"},
	} {
		_, err := parseTestTree(t, "tree:\n  vars: {kind: uat, port: 22, sites: [a]}\n  seq:\n  - "+tc.line+
			"\n    envs: {OWN: x}\n    def_envs: {DEF: x}\n    args: [a]\n")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s:\n  the error is %v\n  want %s", tc.line, err, tc.want)
		}
		var list ParseErrors
		if errors.As(err, &list) && len(list) != 1 {
			t.Errorf("%s: %d errors: %v", tc.line, len(list), err)
		}
	}
}

// All the errors are found, also in the sub-nodes, and the ones in a block scalar have their position
func TestExpressionErrorsAreCollected(t *testing.T) {
	_, err := parseTestTree(t, `tree:
  title: !expr vars.a
  cwd: !expr vars.b
  max_proc: !expr vars.c
  seq:
    - title: !expr |
        "x" +
          vars.d
      args: [a, !expr vars.e]
    - if: false
      title: !expr "'a' +"
      args: [a, !expr kind, !expr vars.fine]
`)
	var list ParseErrors
	if !errors.As(err, &list) {
		t.Fatal(err)
	}
	var got []string
	for _, e := range list {
		got = append(got, fmt.Sprintf("%d:%d %s", e.Pos.Line, e.Pos.Column, strings.SplitN(e.Message, " (", 2)[0]))
	}
	want := []string{"2:16 unknown variable vars.a", "3:14 unknown variable vars.b", "4:19 unknown variable vars.c",
		"8:11 unknown variable vars.d", "9:23 unknown variable vars.e", "11:25 invalid expression: unexpected token EOF",
		"12:23 unknown name kind"}
	if !slices.Equal(got, want) {
		t.Errorf("the errors are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestExpressionInInclude(t *testing.T) {
	_, err := parseTestTree(t, `tree:
  seq:
    - {include: job, vars: {user: root}}
    - {include: job}
job:
  args: [ssh, !expr vars.user + "@host"]
`)
	if err == nil || !strings.Contains(err.Error(), ":6:21: unknown variable vars.user, it is not set where it is included") {
		t.Errorf("the error is %v", err)
	}
}

// The result of an expression is used as it is: the braces in it are not variables
func TestExpressionResultIsNotSubstituted(t *testing.T) {
	tree := loadTestTree(t, `
tree:
  vars:
    kind: uat
    braces: !expr '"{" + "kind}"'
    raw: !raw "{kind}"
  args: ["{braces}", !expr '"{" + "kind}"', !expr vars.raw]
`)
	if got := strings.Join(tree.Root.Calculated.Args, " "); got != "{kind} {kind} {kind}" {
		t.Errorf("the args are %s", got)
	}
}

func TestExpressionGivesNoArgs(t *testing.T) {
	_, err := parseTestTree(t, "tree:\n  args: !expr '[]'\n")
	if err == nil || !strings.Contains(err.Error(), "a run node needs args, but the result of the expression is an empty list") {
		t.Errorf("the error is %v", err)
	}
}
