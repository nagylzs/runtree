# Dependencies and locks

The structure of a tree says what runs in order and what runs in parallel. Dependencies and locks order the steps
across the branches of the tree, so the tree can be organized by what it does (e.g. per component, or per server),
and runtree still runs everything in parallel as much as possible.

## Dependencies

`provides` and `requires` list names of resources (any strings). A node that requires a resource is not started
until a node that provides it has finished without an error:

```yaml
tree:
  par:
    - title: "build"
      provides: [binary]
      args: [make, build]
    - title: "deploy"
      requires: [binary]
      args: [make, deploy]
```

- A node provides its resources when it finishes without an error: Success, or Skipped. A failed node does not
  provide.
- When the tree starts, nothing is provided. A resource stays provided until a node that provided it is
  [run again](gui.md#operations) or [reset to waiting](gui.md#operations): then it is **unprovided** (unless another
  node provides it too), and the nodes that require it wait for the new run. The GUI asks which resources to
  unprovide, so you can keep some of them.
- The names can use [variables](variables.md#variables), e.g. `provides: ["binary-{branch}"]`.
- `provides` and `requires` are not inherited. Under a seq or par node they still work as expected: the node is
  finished when its sub-nodes are, and the scheduler does not start anything below a node that is blocked.
- The names are independent of the lock names.

A tree can deadlock, e.g. when nothing provides a required resource, or two nodes require what the other one provides:
runtree does not detect it, the nodes simply wait. The Properties tab of the GUI shows what a node requires and
provides, and what it is waiting for.

## Locks

Some resources can only be used by one process (or one group of processes) at a time: a build server, a database
during a migration, the load balancer while a server leaves or joins the pool. Name them in `xlocks` or `rlocks`:

```yaml
tree:
  par:
    - {title: "build a", xlocks: [build-server], args: [make, a]}
    - {title: "build b", xlocks: [build-server], args: [make, b]}
```

- **xlocks** are exclusive: while a node holds the lock, no other node can lock the same name.
- **rlocks** are held by a subtree: the topmost node that lists the name holds it, and the nodes below it share it.
  Other nodes cannot lock the name (with `xlocks` or `rlocks`) meanwhile.

A node acquires all of its locks at once when it becomes Running, and it releases them when it gets another status
(a paused node keeps them). A node that cannot acquire its locks is [blocked](execution.md#blocking): the scheduler
waits until the locks are released. Starting a node by hand (Run) also needs its locks.

A seq or par node with locks holds them from the moment its first sub-node becomes active until all of its sub-nodes
are finished. So a lock on a seq or par node covers a group of steps:

```yaml
tree:
  par:
    - title: "maintenance window of db01"
      rlocks: [db01]
      seq:
        - [systemctl, stop, app]
        - [./migrate-database]
        - [systemctl, start, app]
    - title: "backup of db01"
      xlocks: [db01]          # waits until the whole maintenance window has finished
      args: [./backup, db01]
```

- Lock names can use variables, e.g. `rlocks: ["{host}"]`.
- `xlocks` are not inherited. `rlocks` are inherited (the sub-nodes share the lock of their parent); a node's own
  `rlocks` replace the inherited ones.
- A name cannot be in both the `xlocks` and the `rlocks` of a node, also not in an inherited `rlocks`: the node would
  wait for the lock of its own group. It is an error when the tree is loaded.
- Locks can deadlock too (two nodes that wait for the lock that the other one holds): runtree does not detect it.

The [locks example](../examples/08-locks.rt.yaml) shows both kinds.

### Locks between runs

The locks above work inside one run. Two runtrees that run at the same time (two different trees, or the same tree
started twice with different [variables](variables.md#variables-from-the-command-line)) share a lock when its name
starts with `file:`. It is a lock file:

```yaml
tree:
  par:
    - title: "build"
      xlocks: ["file:locks/build_server.lock"]      # one build at a time, in all the runs
      args: [./build.sh]
    - title: "deploy on {host}"
      xlocks: ["file:locks/host_{host}.lock"]       # one deploy on a host at a time
      lock_timeout: 30m
      seq: [...]
```

- A relative path is relative to the directory of the tree file that was started, like the
  [`lock`](practice.md#running-a-tree-once-at-a-time) of the root node. Variables work as in other lock names. The
  file is on the machine of runtree, not on the host of the runner.
- The path is made absolute and clean before it is used, so two spellings of a file are the same lock.
- Inside the run nothing changes: the name is a lock name like the others, in `xlocks` or in `rlocks`. Between the
  runs both kinds are exclusive: while a node of one run holds the file, no node of another run gets it.
- The file is created when it is needed, and it is never deleted. Its directory has to exist: it is an error when the
  tree is loaded (`--check` reports it too, without opening the files).

A node locks its files when it would become Running, with its other locks: first the locks inside the run, then the
files, in the order of their paths. It is all or nothing: when another runtree holds one of the files, the node
releases the files that it has just locked, and it stays [blocked](execution.md#blocking). So a node never holds a
lock file while it waits for another one of its own.

A blocked node waits. There is no event when another process releases a file, so runtree tries again every few
seconds. There is no queue: when several runs wait for a file, any of them may get it.

- Its status is "blocked: file lock". **Blocked by** in the Properties tab tells the file, who holds it (as the lock
  file says) and since when the node waits; the [events](logging.md#events) tell it too.
- `lock_timeout` limits the wait: `30m`, `90s` (a duration with a unit, like [`timeout`](execution.md#timeouts)), or
  `0` for a node that does not wait at all. When the time is over, the node fails: it gets the status of its
  [`on_error`](execution.md#errors), and the message tells who holds the file. Without `lock_timeout` it waits until
  it gets the files. It is inherited.
- A failed node tries again when it is reset (**Reset**), or when a node below it is run by hand. An operation (Run)
  does not wait for a lock file: it fails when another runtree holds it.
- The files are held as long as the other locks of the node: a paused node keeps them, and a seq or par node holds
  them from its first active sub-node until all of its sub-nodes are finished.
- They are locks of the kernel (`flock`, `LockFileEx` on Windows): when runtree exits in any way, they are released.

While a node holds a file, the file tells who it is, like the lock file of a tree: the pid of runtree in the first
line, then who started it ([`--user`](practice.md#several-persons-with-one-account) is used for the name), from where,
when, the tree file, and the title and the path of the node:

```
12345
alice@deploy01 since 2026-12-18 10:30:00 +0100, tree /srv/trees/deploy.rt.yaml, node deploy on web01 (deploy all › deploy on web01)
```

With the lock of a tree:

- The `lock` of the root node and `--lock` are the same kind of lock. A tree whose `lock` is `locks/host_web01.lock`
  does not start while a node of another run holds that file, and while that tree runs, the node waits.
- A lock file of the run itself (`lock`, `shared_lock`, `--lock`, `--shared-lock`) cannot be a lock file of a node:
  the node would wait for its own run. It is an error when the tree is loaded.
- [`runtree-headless`](headless.md#when-the-run-ends) does not end the run while a node waits for a lock file.
- Two runs can deadlock with nested locks (a node holds file A and a node below it wants file B, in another run the
  other way round), and runtree does not detect it. `lock_timeout` is the way out.
