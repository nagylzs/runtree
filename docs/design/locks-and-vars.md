# Design: locks between runs, and variables from outside

Status: sections 1 to 4 are done (2026-12-18), "Later" is a plan. The user documentation is in [Locks between
runs](../coordination.md#locks-between-runs), [A shared lock](../practice.md#a-shared-lock) and [Variables from the
command line](../variables.md#variables-from-the-command-line). What was built differently is listed at the end.

Three additions for trees that several people start on one machine (a deploy server), and for trees that are
started with different values.

## 1. File locks: `xlocks` and `rlocks` that work between runs

Today `xlocks` and `rlocks` only work inside one run. Two runtrees that run at the same time (two different trees,
or the same generated tree with different selections) cannot share "only one build at a time" or "only one deploy
on this host at a time". The root `lock` does not help: it refuses to start, it cannot wait, and it covers the
whole tree instead of one step.

### Syntax

A lock name that starts with `file:` is a lock file:

```yaml
tree:
  par:
    - title: "build"
      xlocks: ["file:locks/build_server.lock"]
      args: [./build.sh]
    - title: "deploy on {host}"
      xlocks: ["file:locks/host_{host}.lock"]
      lock_timeout: 30m
      seq: [...]
```

- A relative path is relative to the directory of the tree file that was started (like the root `lock`). Variables
  work as in other lock names.
- The file is always on the machine of runtree, not on the host of the runner.
- The path is made absolute and clean before it is used as the lock name, so two spellings of one file are the
  same lock.
- It can be used in `xlocks` and in `rlocks`. Inside one run nothing changes: the name behaves like any other lock
  name (exclusive, or held by a subtree). Between runs both kinds are exclusive.

### Acquiring and waiting

- A node acquires its file locks when it would become Running, together with its other locks: first the locks
  inside the run, then `flock(LOCK_EX | LOCK_NB)` on each file, in the order of the paths.
- All or nothing: when one file is locked by another process, the node releases the files it has just locked, and
  it stays blocked. A node never holds one file lock while it waits for another one of its own.
- A blocked node waits: runtree tries again every few seconds (there is no event when another process releases a
  file). There is no queue, so the order between runs is not guaranteed.
- `lock_timeout` (a node property, inherited, `!expr` allowed) limits the wait for file locks. Not set: wait
  forever, like for the other locks. `0`: do not wait. When the time is over, the node fails (so `on_error` decides
  what happens next), and the message tells who holds the lock.
- The locks are held as long as the other locks of the node: a paused node keeps them, a seq or par node holds them
  from its first active sub-node until all sub-nodes are finished.
- It is a lock of the kernel: when runtree exits in any way, the locks are released.

### The lock file

- Created when it does not exist, never deleted. The directory has to exist: an error when the tree is loaded.
- After locking, runtree writes the same two lines as into the root lock file, and the node: the pid; then who,
  from where, since when, the tree file, and the title and path of the node. `--user` / `RUNTREE_USER` is used
  for the name.
- A blocked node shows this text: in its status ("blocked: file lock"), in the Properties tab, and in the events
  (one event when the wait starts, one when the lock is acquired, with the seconds waited).

### With the other features

- The root `lock` and `--lock` use the same kind of lock, so they work together with file locks: a tree whose root
  `lock` is `locks/host_web01.lock` does not start while a node of another run holds that file, and the other way
  round the node waits.
- A file that is in the root `lock` (or `--lock`) of the same run cannot be a file lock of a node: the node would
  wait for its own run. An error when the tree is loaded.
- `runtree-headless`: a node that waits for a file lock can still start, so the run has not stopped (no exit code
  3). Only `lock_timeout` ends the wait.
- `--check` does not open or lock the files. It reports a missing directory.
- Deadlocks between runs are possible with nested locks (a parent holds A and a sub-node wants B, another run the
  other way round), and runtree does not detect them. `lock_timeout` is the way out.
- Windows: `LockFileEx`, like the root lock.

## 2. A shared root lock

Use case: many small runs may work at the same time (each takes file locks for what it touches), but one big tree
(a full upgrade that reboots the hosts) must not run together with any of them, and they must not start while it
runs.

```yaml
# the small trees
tree:
  shared_lock: locks/dev.lock        # a file or a list, like `lock`
# the big tree
tree:
  lock: locks/dev.lock
```

- `shared_lock` takes `LOCK_SH`, without waiting: when the file is locked exclusively, runtree prints who holds it
  and exits with 75, exactly like `lock`.
- Any number of runs can hold a file shared. A run with `lock` on the same file does not start while any of them
  runs.
- Shared holders do not rewrite the file (there can be several). So that the refusal can still say who they are,
  each one appends a line with its pid, name, time and tree; a line whose pid is not running is ignored, and
  removed by the next holder.
- Only the root node can have it, and `--shared-lock FILE` does the same from the command line.

## 3. Variables from the command line: `--var NAME=VALUE`

For trees with a few switches (skip a part, choose a branch), without editing the tree file or generating one.

```
runtree --var branch=release --var skip_os_upgrade=true upgrade.rt.yaml
```

```yaml
tree:
  def_vars:
    branch: main
    skip_os_upgrade: false
  seq:
    - title: "upgrade the OS"
      if: 'not vars.skip_os_upgrade'
      args: [./os-upgrade.sh]
    - args: [./build.sh, "{branch}"]
```

- It sets a variable of the root node, and it wins over the root's own `vars` and `def_vars` with that name. The
  other values of the root block see the new value. Sub-nodes that set the same name still override it, as today.
- The name has to be in the `vars` or `def_vars` of the root node, otherwise it is an error. So the root block is
  the list of what can be set, and a typo does not silently do nothing.
- The type follows the value in the tree. For a string, the text is used as it is (`--var version=1.10` stays
  `"1.10"`). For a boolean, a number or a list, the text is read as YAML (`true`, `8080`, `[shop, blog]`), and a
  value of another type is an error.
- It can be given several times; the last one wins for a name.
- All three programs have it (`runtree`, `runtree-tui`, `runtree-headless`), also with `--check`, which then checks
  the tree with these values.
- The Vars tab marks these variables ("command line"), and the log database saves them with the run, so
  `--show-runs` can tell what a run was started with.
- The values are visible in the process list and in the log: not for passwords.

## 4. Variables from a file: `--vars-file FILE[#POINTER]`

```
runtree --vars-file settings/shop_dev.yml#/deploy deploy.rt.yaml
```

- The file is YAML (so JSON works too). A relative path is relative to the current directory, like the other
  command line paths.
- `#POINTER` selects an object inside the file, as a JSON Pointer (RFC 6901): `#/deploy`, `#/systems/0`. Without
  it, the top level object is used. The selected value has to be an object; its keys are the variable names.
- The values can be what a variable can be today: a string, a number, a boolean, a list of strings. A key that is
  not a valid variable name, or a value of another kind, is an error (but see "Later" below).
- The variables are set like with `--var`, with one difference: the names do not have to be in the root block (a
  settings file can have more keys than one tree uses). `--check` warns about names that the tree never uses.
- It can be given several times, a later file wins. `--var` wins over every file.
- The log database saves the path, the pointer and the values that were used.

### Later, when it is needed

- **Objects as values.** A variable could be an object or a list of objects, for expressions only (like numbers
  and booleans today, `{name}` would be an error): `vars.systems[vars.name].branch`. With this, one tree can
  repeat a subtree over a selection (`for_vars`) and look up the data of each item from a settings file. Map
  functions (`keys`, `values`) could be turned on with sorted keys, so the result is the same in every run.
- **Loading inside the tree.** A node property (`vars_file: "settings/{name}.yml#/deploy"`) that loads variables
  for a subtree, with the same rules. Together with `for_vars`, every repeated sub-node can load its own file.
- **Declared parameters.** When the root block has types and choices for its variables, the GUI and the TUI can
  ask for them before the run. `--var` and `--vars-file` are the base for that.

## What was built differently

- **`lock_timeout` is a duration with a unit** (`30m`, `90s`), not a number of seconds: like `timeout`, where a
  number without a unit is an error. `0` does not wait.
- **A value from outside is not substituted**: `{name}` in a value of `--var` or of a vars file stays as it is (like
  `!raw`).
- **`--var` for a variable whose value is an expression** in the tree: its type is not known, so the text is a
  boolean, a number or a list when it reads as one in YAML, and a string otherwise (or in quotes).
- **`--var` for a name that is only in a vars file** is allowed, its type follows the value in the file.
- **The root block is what the tree file has in the root node.** When the root node only includes one object, the
  `vars` and `def_vars` of that object are not in it (but `--vars-file` can set them, and the `def_vars` of the
  object do not replace them).
- **The lines of the shared holders are removed when the file is free**: the next run that finds nobody holding it
  empties it (it locks it exclusively for a moment). A holder cannot remove its own line while others hold the file.
- **An operation does not wait**: Run on a node fails when another runtree holds a lock file that it needs.
- **A node that fails because of `lock_timeout`** can be reset (also a seq or par node), and it tries again when a
  node below it is run by hand. When its `on_error` is `paused`, it has no locks while it is paused.
- **The "unused" warning of `--check`** looks at the text of the loaded files: `{name}`, `vars.name` and
  `vars["name"]` in the expressions, the keys of `ifeq` and `ifneq`, the list names of `for_vars`, and the root
  block.
- **The log database** has a new column (`runs.vars`, schema version 2). An older runtree cannot save into a
  database that a newer one has upgraded.
