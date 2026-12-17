# Expressions

`{name}` puts the value of a variable into a string. When a value has to be calculated, or a condition is more than
comparing a variable to a text, use an expression: the `!expr` tag, and the `if` property.

```yaml
tree:
  vars:
    kind: uat
    sites: [shop, blog]
    branch: !expr 'vars.kind == "dev" ? "main" : vars.kind'
    live_sites: !expr 'map(vars.sites, # + "-live")'
  seq:
    - title: "migrate the database"
      if: 'vars.kind in ["uat", "prod"]'
      args: [./migrate.sh, "{kind}"]
    - for_vars:
        site: live_sites
      par:
        - [./deploy.sh, "{site}", "{branch}"]
```

The expressions are calculated once, when the tree is loaded: `runtree --check` finds their errors, and the Vars tab
shows the results. They cannot depend on what happens while the tree runs.

## Where they can be used

- **`!expr`** can be the value of every property where `{name}` can be used (`title`, `args`, `cwd`, `envs`, `vars`...),
  and an item of their lists. It can also be the value of `max_proc`, `timeout`, `success_exit_codes`, `status`,
  `on_error`, `children_on_error`, `system_envs`, `expanded`, `expand_on_active` and `collapse_on_finished`.
- **`if`** is always an expression, without a tag.
- `id`, `type`, `include`, `lock`, `inherit_vars`, `inherit_envs` and the lists of nodes cannot be expressions: they are
  needed before the variables are calculated.

The whole value is the expression: `{name}` is not replaced in it, and it cannot be a part of a string. To use the result
in the middle of a string, put it into a variable (`branch` above).

## Quotes

**Put expressions in single quotes.** YAML reads the value before runtree does, and without quotes two of its rules
break expressions:

| Written | What happens |
|---------|--------------|
| `!expr vars.a == "x" ? "y" : "z"` | a YAML error, because of the colon with a space after it |
| `!expr map(vars.sites, # + "-live")` | `#` after a space starts a comment, so the expression is `map(vars.sites,` |

Texts inside the expression can be in double quotes then. A simple one (`!expr vars.kind`, `if: vars.kind == "uat"`)
works without quotes.

## Names

| Name | What it is |
|------|------------|
| `vars.kind`, `vars["my-host"]` | a [variable](variables.md): a string, a list, a number or a boolean |
| `envs.STAGE` | an environment variable that **the tree** sets: the `envs` of the node and its parents |
| `tree.dir` | the directory of the tree file that was started, e.g. `!expr 'tree.dir + "/deploy.sh"'` |

- An unknown name is an error (and not a warning, like in `{name}`): a typo in a condition would silently leave out a
  step. When a variable is optional, say it: `vars.site ?? ""` (the value after `??` is used when it is not set), or
  `"site" in vars`.
- The name in `vars[...]` has to be a text in quotes, it cannot be calculated.
- `vars` can use each other in any order. In its own value, a variable means the inherited value, like in `{name}`.
- `vars`, `def_vars`, `if`, `ifeq`, `ifneq`, `envs` and `def_envs` can only use the **inherited** `envs`, the other
  properties can use the ones of the node too.
- The environment of the runner (e.g. `HOME`) is not in `envs`, and neither are the [default environment
  variables](variables.md#default-environment-variables): they are only known when the process starts.

## Results

The result must have the type that the property needs. Numbers are not converted to strings: write
`string(vars.port)`.

As an item of a list, a list is inserted item by item, so an argument can be optional:

```yaml
vars:
  force: true
args: [./deploy.sh, !expr 'vars.force ? ["--force"] : []', "{site}"]
```

Variables can be numbers and booleans (`force: true`), but only expressions can use these: `{force}` is an error.

## Conditions

A node with `if` is only in the tree when the result is true:

```yaml
- title: "back up the old site"
  if: '(vars.old_site ?? "") != ""'
  args: [./backup.sh, !expr 'vars.old_site ?? ""']
```

- The result must be true or false: `if: vars.site` is an error when `site` is a string.
- A node that is left out is not in the tree at all, with its sub-nodes. What it `provides` is not provided.
- When a node includes a single object, and the object is left out by its own condition, then the node is left out too.
- It can be used with [`ifeq` and `ifneq`](tree-files.md#conditions): all of them have to be true. These are checked
  first, `if` is not calculated when they leave out the node.

## The language

The expressions are in the [Expr](https://expr-lang.org/docs/language-definition) language. The most useful parts:

| | |
|-|-|
| compare | `==` `!=` `<` `>` `in` `not in` `startsWith` `endsWith` `contains` `matches` |
| combine | `and` `or` `not` (or `&&` <code>&#124;&#124;</code> `!`) |
| choose | `condition ? a : b`, `vars.name ?? "default"` |
| texts | `a + b`, `replace(s, "-", "_")`, `split(s, ",")`, `upper(s)`, `lower(s)`, `trim(s)`, `string(n)` |
| lists | `map(list, # + "-live")`, `filter(list, # != "blog")`, `join(list, " && ")`, `concat(a, b)`, `len(list)` |

`#` is the item in `map` and `filter`. `??` cannot be next to `==` or `!=` without parentheses.

The functions whose result can change from one run to another (`now`, `date`, `duration`, `timezone`, `keys`, `values`,
`toPairs`) are turned off.
