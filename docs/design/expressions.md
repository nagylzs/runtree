# Design: computed values (`!expr`), conditions (`if`) and default environment variables (`def_envs`)

Status: a plan (2026-12-17). Step 1 (`def_envs`) is done, the rest is not implemented. The expressions below were tried with
[Expr](https://expr-lang.org) 1.18.2 (MIT license) and yaml.v3.

## What real trees need

From a set of deploy and upgrade trees (about 2500 lines):

| What they do now | What is missing |
|---|---|
| a condition on another variable that happens to have the right value (`ifeq: {db_host: db02}` for "is this the shop") | conditions with `or`, `and`, lists |
| a step that is only there when a variable is set (`ifneq: {offline_name: ""}`) | nothing, but it is hard to read |
| the same names written twice, with two endings (`[shop-prod, blog-prod]` and `[shop-replica, blog-replica]`) | a list made from another list |
| long command chains that repeat the same two scripts for each site | the same, joined into a string |
| `branch` set next to `kind` everywhere, although it follows from it | a value that depends on another one |
| an optional flag of a command, written into a whole-command variable | an optional item in `args` |
| the absolute path of a script that is next to the tree file | the directory of the tree file |
| an environment variable that was removed from the trees, because it overwrote the value of the user who started them | a default for the environment: step 1 |

## Step 1: `def_envs`, without expressions

```yaml
tree:
  def_envs:
    DEPLOY_USER: "shared desktop"   # only when it is not set, or it is empty
  args: [deploy.sh]
```

It is to `envs` what `def_vars` is to `vars`. The value that the user has is in the environment of the **runner**, and
that is only known when the process starts: for an ssh runner, it is the environment on the other host. An expression is
calculated when the tree is loaded, so it cannot decide this. So the runner does it, when it has the whole environment
of the process: it sets the `def_envs` whose name is missing or empty (like `${NAME:-value}` in a shell).

- The sub-nodes inherit it (with `inherit_envs`); the `envs` of the tree win over it.
- The protocol of the runners gets a new field, so its version changes: an `rtrunner` that was installed by hand has to
  be updated together with runtree (runtree uploads the managed ones itself).

## Step 2: `!expr` and `if`

```yaml
tree:
  vars:
    kind: uat
    sites: [shop, blog]
    branch: !expr 'vars.kind == "dev" ? "master" : vars.kind'
    prod_sites: !expr 'map(vars.sites, # + "-prod")'
    to_maintenance: !expr 'map(vars.sites, # + "-add-maintenance.sh") | join(" && ")'
  seq:
    - title: "migrate the database"
      if: vars.kind in ["uat", "prod"]
      args: [migrate.sh, "{kind}"]
    - title: "upgrade the demo site"
      if: (vars.demo_site ?? "") != ""
      args: [upgrade.sh, !expr vars.demo_site]
```

### Names

| Name | What it is |
|---|---|
| `vars` | the variables: `vars.kind`, or `vars["my-host"]` for any name |
| `envs` | the environment variables **that the tree sets** (`envs` of the node and its parents): `envs.STAGE` |
| `tree.dir` | the directory of the tree file that was started |

There are no bare names: `kind` alone is an error, that tells `vars.kind`.

- **An unknown name is an error**, also for `--check`. (Expr would give an empty value, so a typo in a condition would
  silently leave out a step.) Where a variable is optional, say it: `vars.demo_site ?? ""`, or `"demo_site" in vars`.
- The name in `vars[...]` has to be a constant: the order of the calculation and the check of the names depend on it.
- `envs` does not have the environment of the runner (see step 1). The error of an unknown name tells this.

### `!expr`

- The whole value is the expression. `{name}` is not substituted in it.
- It can be the value of the properties where `{name}` works today, and of the numbers, booleans and lists (`max_proc`,
  `xlocks`). Not of `id`, `type`, `include`, `lock` and the lists of nodes: those are needed before the variables.
- The result must have the type of the property. A number is not converted silently: `string(vars.port)`.
- As an item of a list, a result that is a list is inserted item by item, so an optional flag is
  `args: [deploy.sh, !expr 'vars.force ? ["--force"] : []']`.

### `if`

- The value is always an expression, without a tag. The result must be true or false: `if: vars.name` is an error when
  it is a string.
- Like `ifeq` and `ifneq`, it is decided when the tree is loaded, and the node is not in the tree when it is false. They
  stay, a node can have all of them.
- It is not the "if" node of TODO.md, that would run a command and decide while the tree runs.

### Quotes

YAML reads the value first, and two of its rules break expressions without quotes:

| Written | What happens |
|---|---|
| `!expr vars.a == "x" ? "y" : "z"` | a YAML error, because of the colon with a space after it |
| `!expr map(vars.sites, # + "-prod")` | the `#` after a space starts a comment: the expression is `map(vars.sites,` |

So the rule of the documentation: put it in single quotes. The error of an incomplete expression should tell about the
`#` too.

### Limits

- Calculated once, when the tree is loaded, with the same result each time: no clock, files, commands or random order
  (`now`, `date`, `duration`, `timezone`, `keys`, `values` and `toPairs` are turned off).
- No functions of our own, and no functions defined in tree files. Expr has `map`, `filter`, `join`, `split`, `replace`,
  `concat` and `startsWith`.
- Expr always terminates, and limits its memory.

### Editors

The language server shows the errors, with the position in the expression; hover works on `vars.name` like on `{name}`.
The schema has `if`, and the VS Code extension registers the `!expr` tag. To be tried: how the YAML extension validates
`max_proc: !expr ...`, where the schema expects a number.

## Step 3, later: lists of objects

```yaml
- for_vars:
    app:
      - {name: shop, host: web01, flags: [--force]}
      - {name: blog, host: web02, flags: []}
  par:
    - title: !expr vars.app.name
      args: [ssh, !expr '"root@" + vars.app.host', deploy.sh, !expr vars.app.flags]
```

This removes the longest repetitions of the real trees (15 times the same `vars` + `include`), but `{app.name}` in
strings changes what is substituted today, so it needs its own plan.

## Decisions (2026-12-17)

1. An empty environment variable is "not set" for `def_envs`.
2. An unknown variable in an expression is an error, not a warning as in `{name}`.
3. `node` (`node.id`, `node.title`, `node.parent`) is not in the first version: the trees above have no place for it. If it
   is added later: `node.title` cannot be used in what it is made from (`vars`, `def_vars`, `if`, `title`), a generated id
   can change when the file changes, and a new `seq` around a node changes its parent. The status, the exit code and the
   sub-nodes are not known at load time.

Still open: whether a list is inserted into a list (the optional flag above). Proposed: yes.
