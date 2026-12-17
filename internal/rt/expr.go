package rt

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// Expressions (docs/expressions.md): the values that are tagged !expr, and the if property. They are calculated once,
// when the tree is loaded, with the variables (vars), the environment variables that the tree sets (envs) and tree.dir.

// ExprTag marks a value in a tree file that is an expression
const ExprTag = "!expr"

// Expression is the source of an expression: a value of the tree file that is tagged !expr. It is a type of its own,
// so that the properties that cannot be an expression do not take it for a string.
type Expression string

// The string properties of Parsed have the expressions as strings with these marks (and not as Expression). exprListMark
// is for an expression that gives a whole list, not an item.
const (
	exprMark     = "\uE001" + ExprTag + " "
	exprListMark = "\uE002" + ExprTag + " "
)

// exprText returns the value of a property for the getters of the strings: the expressions in it are marked strings. The
// value of a list property can be a single expression too (list).
func exprText(raw map[interface{}]interface{}, name string, list bool) map[interface{}]interface{} {
	v, ok := raw[name]
	if !ok {
		return nil
	}
	mark := func(v interface{}) interface{} {
		if e, ok := v.(Expression); ok {
			return exprMark + string(e)
		}
		return v
	}
	switch tv := v.(type) {
	case Expression:
		if list {
			v = []interface{}{exprListMark + string(tv)}
		} else {
			v = mark(tv)
		}
	case []interface{}:
		items := make([]interface{}, len(tv))
		for i, item := range tv {
			items[i] = mark(item)
		}
		v = items
	case map[interface{}]interface{}:
		m := make(map[interface{}]interface{}, len(tv))
		for k, item := range tv {
			m[k] = mark(item)
		}
		v = m
	}
	return map[interface{}]interface{}{name: v}
}

// hasExpr tells if a value of the tree file is an expression, or it has one in it (at any depth)
func hasExpr(v interface{}) bool {
	switch tv := v.(type) {
	case Expression:
		return true
	case []interface{}:
		for _, item := range tv {
			if hasExpr(item) {
				return true
			}
		}
	case map[interface{}]interface{}:
		for _, item := range tv {
			if hasExpr(item) {
				return true
			}
		}
	}
	return false
}

// exprError is an error in an expression. Its position is in the expression: line is 1-based (0 when it is not known),
// col is 0-based.
type exprError struct {
	src       string
	line, col int
	msg       string
	syntax    bool   // the expression cannot be parsed
	undefined string // the name of the unknown variable, or ""
	env       bool   // undefined is an environment variable
}

func (e *exprError) Error() string {
	return e.msg
}

// asPropertyError returns the error of an expression in a property value
func asPropertyError(err error, prop, key string, item int) error {
	var pe *propertyError
	if errors.As(err, &pe) {
		return err // from the calculation of another variable
	}
	res := &propertyError{name: prop, key: key, item: item, msg: err.Error()}
	errors.As(err, &res.expr)
	return res
}

// nameRef is a reference to a variable or an environment variable in an expression
type nameRef struct {
	name     string
	optional bool // it can be unknown: vars.name ?? "", or the expression has "name" in vars
	from     int  // its position, in characters
}

type compiledExpr struct {
	program    *vm.Program
	vars, envs []nameRef
	// the names that are tested with "name" in vars (and in envs)
	testedVars, testedEnvs map[string]bool
	err                    error
}

// disabledBuiltins are the functions of Expr whose result is not the same each time
var disabledBuiltins = []string{"now", "date", "duration", "timezone", "keys", "values", "toPairs"}

// compileExpr parses and checks an expression. The names of the variables are known, but not if they exist.
func (t *Tree) compileExpr(src string) *compiledExpr {
	if c, ok := t.exprs[src]; ok {
		return c
	}
	if t.exprs == nil {
		t.exprs = make(map[string]*compiledExpr)
	}
	c := &compiledExpr{testedVars: make(map[string]bool), testedEnvs: make(map[string]bool)}
	t.exprs[src] = c
	if strings.TrimSpace(src) == "" {
		c.err = &exprError{src: src, msg: "the expression is empty"}
		return c
	}
	opts := []expr.Option{expr.Env(map[string]any{
		"vars": map[string]any{}, "envs": map[string]any{}, "tree": map[string]any{"dir": ""}})}
	for _, name := range disabledBuiltins {
		opts = append(opts, expr.DisableBuiltin(name))
	}
	cfg := conf.CreateNew()
	for _, opt := range opts {
		opt(cfg)
	}
	tree, err := parser.ParseWithConfig(src, cfg)
	if err != nil {
		c.err = newExprError(src, "invalid expression: ", err)
		return c
	}
	if c.err = c.findNames(src, tree.Node); c.err != nil {
		return c
	}
	if c.program, err = expr.Compile(src, opts...); err != nil {
		c.err = newExprError(src, "invalid expression: ", err)
	}
	return c
}

// newExprError converts an error of Expr
func newExprError(src string, prefix string, err error) error {
	res := &exprError{src: src, msg: prefix + err.Error()}
	var fe *file.Error
	if errors.As(err, &fe) {
		res.line, res.col = fe.Line, fe.Column
		res.msg = prefix + fe.Message
		res.syntax = true
	}
	return res
}

// errorAt returns an error at a position of the expression (in characters)
func errorAt(src string, from int, format string, args ...any) *exprError {
	e := &file.Error{Location: file.Location{From: from}}
	e = e.Bind(file.NewSource(src))
	return &exprError{src: src, line: e.Line, col: e.Column, msg: fmt.Sprintf(format, args...)}
}

type visitorFunc func(n ast.Node)

func (f visitorFunc) Visit(n *ast.Node) {
	f(*n)
}

// findNames collects the variables that the expression uses, and it checks the names: only vars, envs and tree can be
// used, and only with a constant name after them
func (c *compiledExpr) findNames(src string, root ast.Node) error {
	used := make(map[ast.Node]bool)     // the vars, envs and tree identifiers that are used in a good way
	optional := make(map[ast.Node]bool) // the references that can be unknown
	lets := make(map[string]bool)
	calls := make(map[ast.Node]bool)
	var err error
	fail := func(n ast.Node, format string, args ...any) {
		if err == nil {
			err = errorAt(src, n.Location().From, format, args...)
		}
	}
	// the values on the left side of ?? can be missing
	var markOptional func(n ast.Node)
	markOptional = func(n ast.Node) {
		switch n := n.(type) {
		case *ast.ChainNode:
			markOptional(n.Node)
		case *ast.MemberNode:
			optional[n] = true
			markOptional(n.Node)
		case *ast.BinaryNode:
			if n.Operator == "??" {
				markOptional(n.Left)
				markOptional(n.Right)
			}
		case *ast.ConditionalNode:
			markOptional(n.Exp1)
			markOptional(n.Exp2)
		}
	}
	ast.Walk(&root, visitorFunc(func(n ast.Node) {
		switch n := n.(type) {
		case *ast.VariableDeclaratorNode:
			lets[n.Name] = true
		case *ast.CallNode:
			calls[n.Callee] = true
		case *ast.BinaryNode:
			switch n.Operator {
			case "??":
				markOptional(n.Left)
			case "in":
				id, ok := n.Right.(*ast.IdentifierNode)
				if !ok || id.Value != "vars" && id.Value != "envs" {
					return
				}
				name, ok := n.Left.(*ast.StringNode)
				if !ok {
					fail(n.Left, `the name before "in %s" must be a constant, e.g. "name" in %s`, id.Value, id.Value)
					return
				}
				used[id] = true
				if id.Value == "vars" {
					c.testedVars[name.Value] = true
				} else {
					c.testedEnvs[name.Value] = true
				}
			}
		}
	}))
	ast.Walk(&root, visitorFunc(func(n ast.Node) {
		m, ok := n.(*ast.MemberNode)
		if !ok {
			return
		}
		id, ok := m.Node.(*ast.IdentifierNode)
		if !ok || id.Value != "vars" && id.Value != "envs" && id.Value != "tree" {
			return
		}
		used[id] = true
		name, ok := m.Property.(*ast.StringNode)
		if !ok {
			fail(m.Property, `the name in %s[...] must be a constant, e.g. %s["name"]`, id.Value, id.Value)
			return
		}
		ref := nameRef{name: name.Value, optional: optional[m] || m.Optional, from: id.Location().From}
		switch id.Value {
		case "vars":
			ref.optional = ref.optional || c.testedVars[ref.name]
			c.vars = append(c.vars, ref)
		case "envs":
			ref.optional = ref.optional || c.testedEnvs[ref.name]
			c.envs = append(c.envs, ref)
		case "tree":
			if ref.name != "dir" {
				fail(id, "unknown name tree.%s (there is only tree.dir)", ref.name)
			}
		}
	}))
	ast.Walk(&root, visitorFunc(func(n ast.Node) {
		id, ok := n.(*ast.IdentifierNode)
		if !ok || used[id] || lets[id.Value] {
			return
		}
		switch {
		case id.Value == "vars" || id.Value == "envs" || id.Value == "tree":
			fail(id, `%s can only be used with a name after it, e.g. %s["name"]`, id.Value, id.Value)
		case calls[id]:
			fail(id, "unknown function %s", id.Value)
		case IsVarName(id.Value):
			fail(id, "unknown name %s (a variable is vars.%s, a text has to be in quotes)", id.Value, id.Value)
		default:
			fail(id, "unknown name %s", id.Value)
		}
	}))
	return err
}

// exprVars are the variables that an expression can use
type exprVars struct {
	// lookup returns the value of a variable
	lookup func(name string) (interface{}, bool, error)
	// known tells if the variable exists, without calculating it
	known func(name string) bool
}

func exprVarsOf(vars map[string]interface{}) exprVars {
	return exprVars{
		lookup: func(name string) (interface{}, bool, error) {
			v, ok := vars[name]
			return v, ok, nil
		},
		known: func(name string) bool {
			_, ok := vars[name]
			return ok
		},
	}
}

// exprFunc calculates an expression
type exprFunc func(src string, vars exprVars) (interface{}, error)

// evalExpr returns the result of an expression: a string, a bool, an int, a float64, a list ([]interface{}) of these,
// nil, or something else that no property accepts
func (t *Tree) evalExpr(src string, vars exprVars, envs map[string]string) (interface{}, error) {
	c := t.compileExpr(src)
	if c.err != nil {
		return nil, c.err
	}
	varMap, envMap := make(map[string]any), make(map[string]any)
	for name := range c.testedVars {
		if vars.known(name) {
			varMap[name] = nil
		}
	}
	for name := range c.testedEnvs {
		if v, ok := envs[name]; ok {
			envMap[name] = v
		}
	}
	for _, ref := range c.vars {
		v, ok, err := vars.lookup(ref.name)
		if err != nil {
			return nil, err
		}
		if ok {
			varMap[ref.name] = v
		} else if !ref.optional {
			err := errorAt(src, ref.from, "unknown variable %s", refText("vars", ref.name))
			err.undefined = ref.name
			return nil, err
		}
	}
	for _, ref := range c.envs {
		if v, ok := envs[ref.name]; ok {
			envMap[ref.name] = v
		} else if !ref.optional {
			err := errorAt(src, ref.from, "unknown environment variable %s", refText("envs", ref.name))
			err.undefined, err.env = ref.name, true
			return nil, err
		}
	}
	v, err := expr.Run(c.program, map[string]any{"vars": varMap, "envs": envMap, "tree": map[string]any{"dir": t.dir}})
	if err != nil {
		err := newExprError(src, "cannot calculate the expression: ", err)
		var ee *exprError
		if errors.As(err, &ee) {
			ee.syntax = false
		}
		return nil, err
	}
	return exprResult(v), nil
}

// refText returns the reference to a variable as it is written in an expression
func refText(object, name string) string {
	if strings.Contains(name, "-") || !IsVarName(name) {
		return fmt.Sprintf("%s[%q]", object, name)
	}
	return object + "." + name
}

// exprResult converts the result of an expression to the types of the values in the tree files
func exprResult(v interface{}) interface{} {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return int(rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int(rv.Uint())
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.Slice, reflect.Array:
		l := make([]interface{}, rv.Len())
		for i := range l {
			l[i] = exprResult(rv.Index(i).Interface())
		}
		return l
	case reflect.Map:
		return map[interface{}]interface{}{}
	}
	return v
}

// resultError is the error of a result that has a wrong type
func resultError(src string, v interface{}, expected string) error {
	msg := fmt.Sprintf("the result of the expression is %s, expected %s", describeValue(v), expected)
	if expected == "a string" {
		msg += stringHint(v)
	}
	return &exprError{src: src, msg: msg}
}

func stringHint(v interface{}) string {
	switch v.(type) {
	case bool, int, float64:
		return " (string(...) converts it)"
	}
	return ""
}

// stringResult returns the result of an expression that must be a string
func stringResult(src string, v interface{}) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", resultError(src, v, "a string")
	}
	return s, nil
}

// stringsResult returns the result of an expression in a list of strings: a list, or the string of an item
func stringsResult(src string, v interface{}, whole bool) ([]string, error) {
	if s, ok := v.(string); ok && !whole {
		return []string{s}, nil
	}
	l, ok := v.([]interface{})
	if !ok {
		if whole {
			return nil, resultError(src, v, "a list of strings")
		}
		return nil, resultError(src, v, "a string")
	}
	res := make([]string, len(l))
	for i, item := range l {
		if res[i], ok = item.(string); !ok {
			return nil, &exprError{src: src, msg: fmt.Sprintf("item %d of the result of the expression is %s, expected a "+
				"string%s", i+1, describeValue(item), stringHint(item))}
		}
	}
	return res, nil
}

// checkVarResult checks the result of an expression that is the value of a variable
func checkVarResult(src string, v interface{}) error {
	const expected = "a string, a number, a boolean or a list of these"
	items, ok := v.([]interface{})
	if !ok {
		items = []interface{}{v}
	}
	for i, item := range items {
		switch item.(type) {
		case string, int, float64, bool:
		default:
			if !ok {
				return resultError(src, v, expected)
			}
			return &exprError{src: src, msg: fmt.Sprintf("item %d of the result of the expression is %s, expected a "+
				"string, a number or a boolean", i+1, describeValue(item))}
		}
	}
	return nil
}

// resolveScalars returns raw with the results of the expressions in the properties that are not strings (max_proc,
// expanded...), for their getters. Only the properties that have an expression are replaced. The errors are reported,
// and the property is left out (it gets its default value).
func (n *Node) resolveScalars(raw map[interface{}]interface{}, report func(err error)) map[interface{}]interface{} {
	res := make(map[interface{}]interface{}, len(raw))
	for k, v := range raw {
		res[k] = v
		name, _ := k.(string)
		if !scalarExprProperties[name] || !hasExpr(v) {
			continue
		}
		eval := func(v interface{}, item int) (interface{}, bool) {
			e, ok := v.(Expression)
			if !ok {
				return v, true
			}
			r, err := n.Tree.evalExpr(string(e), exprVarsOf(n.Calculated.Vars), n.Calculated.Envs)
			if err != nil {
				report(asPropertyError(err, name, "", item))
				return nil, false
			}
			return r, true
		}
		ok := true
		if l, isList := v.([]interface{}); isList {
			items := make([]interface{}, len(l))
			for i, item := range l {
				var itemOk bool
				items[i], itemOk = eval(item, i)
				ok = ok && itemOk
			}
			res[k] = items
		} else {
			res[k], ok = eval(v, -1)
		}
		if !ok {
			delete(res, k)
		}
	}
	return res
}

// hasScalarExpr tells if the node has an expression in a property that is not a string
func hasScalarExpr(raw map[interface{}]interface{}) bool {
	for name := range scalarExprProperties {
		if hasExpr(raw[name]) {
			return true
		}
	}
	return false
}

// checkExprs reports the expressions of a node that cannot be parsed. It is for the nodes that are left out of the tree
// (by if, ifeq or ifneq), because their expressions are not calculated.
func (n *Node) checkExprs(raw map[interface{}]interface{}, sources *Sources, report func(err error)) {
	check := func(v interface{}, name, key string, item int) {
		if e, ok := v.(Expression); ok {
			if err := n.Tree.compileExpr(string(e)).err; err != nil {
				report(asPropertyError(err, name, key, item))
			}
		}
	}
	checkItems := func(v interface{}, name, key string) {
		check(v, name, key, -1)
		if l, ok := v.([]interface{}); ok {
			for i, item := range l {
				check(item, name, key, i)
			}
		}
	}
	for _, k := range sources.Keys(raw) {
		name, _ := k.(string)
		if !exprProperties[name] {
			continue
		}
		checkItems(raw[k], name, "")
		if m, ok := raw[k].(map[interface{}]interface{}); ok {
			for _, k := range sources.Keys(m) {
				if key, ok := k.(string); ok {
					checkItems(m[k], name, key)
				}
			}
		}
	}
}

// loadIf returns the expression of the if property ("" when there is none)
func loadIf(raw map[interface{}]interface{}) (string, bool, error) {
	v, ok := raw["if"]
	if !ok {
		return "", false, nil
	}
	switch v := v.(type) {
	case bool:
		return fmt.Sprint(v), true, nil
	case Expression:
		return string(v), true, nil
	case string:
		return unraw(v), true, nil
	}
	return "", false, propErrorf("if", "invalid if: it is %s, expected an expression, e.g. vars.name == \"value\"",
		describeValue(v))
}
