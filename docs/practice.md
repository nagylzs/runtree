# Running trees in practice

## Running a tree once at a time

`runtree --lock FILE tree.rt.yaml` locks `FILE` while the tree runs. Another runtree with the same lock file does not
start: it prints who holds the lock, and exits with 75 (`EX_TEMPFAIL`, so a script can try again later):

```
the tree cannot be run now: /srv/runtree/upgrade.lock is locked, the lock file says: pid 12345,
admin@deploy01 since 2026-10-18 10:30:00 +0200, tree /srv/runtree/upgrade.rt.yaml
```

- It is a lock of the kernel (`flock`), not only a pid file: it is released when runtree exits in any way, also when
  it is killed or crashes, so a lock is never left behind. It is held until the processes have exited (see
  [signals and exit](#signals-and-exit)).
- The first line of the file is the pid of the runtree that holds the lock (`kill $(head -1 FILE)` works), the second
  one is who started it, from where, when, and the tree file.
- The file is never deleted, and several trees can use the same one (e.g. all the trees that change the same
  servers).
- `--check` and the `--show-*` options do not use the lock.

### Several persons with one account

When everybody runs the trees as the same user (e.g. `root` on a deploy server), the lock file and the [log
database](logging.md#saving-the-log) would have the same name for every run. `--user NAME`, or the `RUNTREE_USER`
environment variable, gives the name of the person, and it is used there instead of the user name:

```
$ runtree --user alice --lock upgrade.lock upgrade.rt.yaml
$ cat upgrade.lock
12345
alice@deploy01 since 2026-12-17 10:30:00 +0100, tree /srv/runtree/upgrade.rt.yaml
```

The option wins over the variable, and an empty name is the same as none. It is only a label, nothing checks it. The
processes of the local runner get `RUNTREE_USER` in their environment, like the other variables. Where the ssh key
tells who logs in, the server can set it, e.g. in `authorized_keys`:
`command="RUNTREE_USER=alice /usr/local/bin/deploy" ssh-ed25519 ...`.

A tree that must never run twice at the same time can say so itself, then nobody has to remember `--lock`: the `lock`
property of the root node locks the file for every runtree and `runtree-headless` that runs the tree:

```yaml
tree:
  title: "Upgrade all DEV and UAT"
  lock: /var/lock/runtree/upgrade-dev-uat.lock   # a relative path is relative to the tree file
  seq: [...]
```

Only the root node can have a lock, and variables are not substituted in it. With `--lock` too, that file is locked as
well (e.g. a lock file of all the trees that change the same servers, and the lock of the tree). The GUI shows who
holds the lock in a window too (it may be started without a terminal).

### Trees that exclude each other

The `lock` can be a list of files too. Then one tree can exclude several others that may run at the same time as each
other. E.g. the small trees each have their own lock file, so each of them runs once at a time, next to the others:

```yaml
tree:
  title: "Upgrade the DEV databases"
  lock: locks/dev_db_upgrade.lock
  seq: [...]
```

The big tree restarts the servers that they all use, so it locks the files of all of them. It does not start while one
of them runs, and none of them starts while it runs:

```yaml
tree:
  title: "Upgrade all DEV and UAT"
  lock:
    - locks/WARNING.lock               # the other big trees lock this one too
    - locks/dev_db_upgrade.lock        # the locks of the small trees
    - locks/dev_rolling_deploy.lock
    - locks/uat_rolling_deploy.lock
  seq: [...]
```

- All the files are locked, or none: when one of them is locked already, runtree releases the others and exits with 75.
  The message tells which file it is, and who holds it.
- The order of the list does not matter: the files are always locked in the order of their paths, so when two such
  trees start at the same time, one of them runs (in different orders, each could stop the other one).
- A file is locked once, also when it is in the list twice, or it is the file of `--lock` too.
- The list cannot be empty: leave out `lock` when the tree needs no lock.
- The directory of the files must exist (`locks/` here), the files are created when they are needed.

### A shared lock

With many small trees, the big tree would have to list the lock of every one of them. A shared lock turns it around:
the small runs all hold one file together, and the big tree locks that file.

```yaml
# the small trees: any number of them runs at the same time
tree:
  title: "Deploy the shop on DEV"
  shared_lock: locks/dev.lock        # a file, or a list of files, like lock
  seq: [...]
```

```yaml
# the big tree: it does not run together with any of them
tree:
  title: "Upgrade all of DEV (reboots the hosts)"
  lock: locks/dev.lock
  seq: [...]
```

- Any number of runs can hold a file with `shared_lock`. A run with `lock` on the same file does not start while one
  of them runs, and they do not start while it runs: runtree prints who holds the file and exits with 75, exactly
  like with `lock`. Nobody waits.
- `--shared-lock FILE` does the same from the command line. Only the root node can have `shared_lock`, and variables
  are not substituted in it.
- The holders do not rewrite the file, there can be several of them: each one adds a line with `shared`, its pid, and
  who it is. The line of a run that has ended is ignored, and the lines are removed by the next run that finds the
  file free.
- A file that is in both `lock` and `shared_lock` (or `--lock` and `--shared-lock`) is locked exclusively.
- What the small runs must not do at the same time (e.g. two deploys on one host), they say with the
  [lock files of their nodes](coordination.md#locks-between-runs): those wait, instead of exiting.

## Several users

When several people run the same trees, run them on one machine (e.g. a deploy host that everyone logs in to with
ssh), with a shared lock file and log database:

```bash
runtree --lock /srv/runtree/upgrade.lock --log-db /srv/runtree/runs.db /srv/runtree/upgrade.rt.yaml
```

- The users must be able to open the lock file: reading is enough to lock it, writing is needed to record who holds
  it (otherwise the file says who held it before). Create it once for a group:
  `touch /srv/runtree/upgrade.lock; chgrp ops /srv/runtree/upgrade.lock; chmod 664 /srv/runtree/upgrade.lock`.
- The log database can be shared the same way (it must be writable by the group, and on a local filesystem); every
  session is a run in it, with the host and the user.
- On a shared VNC desktop (several users watch the same runtree), keep the default renderer of runtree (do not set
  `GSK_RENDERER`): see [a remote or virtual X server](getting-started.md#a-remote-or-virtual-x-server).
- The lock only works between the runtree processes of the same machine. Locks on network filesystems (NFS) may not
  work between machines, and runtrees on different machines (e.g. on the laptops of the users) cannot coordinate with
  a lock file.

## Signals and exit

| Event | What runtree does |
|-------|-------------------|
| the window is closed | asks for confirmation when there are run nodes that are not Success or Skipped, then exits |
| SIGINT (Ctrl+C in its terminal), SIGHUP (its terminal is closed) | the same as closing the window |
| SIGTERM | exits without confirmation (with exit code 143) |
| SIGKILL, or a crash | exits at once, see below |

When runtree exits, it stops starting nodes, and it terminates the processes that still run: SIGINT, then SIGTERM after
10 seconds and SIGKILL after 10 more, and it waits until they exit (their exits are logged, and saved in the log
database). The window closes right away; runtree prints what it waits for on its terminal. When it is killed, the
processes of the local runner get SIGHUP when their terminals close, and the remote ones are terminated by their
`rtrunner` when the connection is gone.

The exit codes of runtree:

| Code | When |
|------|------|
| 0 | the window was closed |
| 1 | the tree has errors (or a command line error) |
| 75 | the lock file is locked by another runtree |
| 143 | SIGTERM |

The exit code of `runtree` does not depend on the result of the tree; the one of
[`runtree-headless`](headless.md#exit-codes) does.

## Patterns

**Stop a rollout at the first failure.** Upgrade a few servers at a time, and stop starting new ones when one fails;
the ones that are being upgraded finish their steps:

```yaml
- title: "upgrade the servers"
  max_proc: 2
  children_on_error: [paused, freeze]
  for_vars:
    host: [web01, web02, web03, web04]
  par:
    - include: upgrade_host
```

The failed server pauses (look at its terminal, fix it, re-run its failed step or set it to Success), the servers that
were not started yet are frozen: thaw them to go on, or skip them.

**Optional steps.** A step that decides whether the next steps of its seq are needed: when it fails, it counts as
successful, and its next siblings are skipped:

```yaml
- title: "reboot if needed"
  seq:
    - title: "is a reboot needed?"
      on_error: [success, skip]
      args: [test, -f, /var/run/reboot-required]   # exits with 1 when no reboot is needed
    - [shutdown, -r, now]
    - title: "wait until it is back"
      runner: local
      args: [sh, -c, "sleep 10; until nc -z -w1 {host} 22; do sleep 1; done"]
```

Note the direction: the condition succeeds when the next steps are needed. `test ! -f` would skip the reboot exactly
when it is needed.

**Approval gates.** A frozen node stops the tree at that point until someone thaws it:

```yaml
- title: "approve the production deploy"
  status: frozen
  args: [echo, approved]
```

**Local steps in a remote subtree.** Waiting for a host (ping, port checks) must run on the machine of runtree, not on
the host that is rebooting: set `runner: local` (with ssh runners), or `args_prefix: []` (when the subtree runs
`ssh` through `args_prefix`).

**Commands that are expected to fail.** `success_exit_codes: [0, 255]` for `ssh host reboot` (the connection is closed
by the rebooting host), `on_error: success` for a cleanup step that may fail.

**A test run.** `runtree --runner ssh://deploy@test-vm tree.rt.yaml` runs the nodes that do not specify a runner on a
test machine, without changing the tree.

## Pitfalls

**A list of commands only reports the last one.** In `cmd1; cmd2; cmd3` (and in a shell `for` loop), the exit code is
the one of the last command: a failed `cmd1` is not noticed. Chain them with `&&`, or stop the loop at the first error:

```yaml
args: [ssh, root@web01, "lelle-add-maintenance.sh && lelle-del-prod.sh"]
args: [ssh, root@web01, "for dom in a.example b.example; do rsync -a /certs/$dom.crt backup:/certs/ || exit $?; done"]
```

Or make each command a node of its own: then runtree shows which one failed.

**YAML joins the lines of a quoted string.** A double-quoted string that spans several lines becomes one line, the
line breaks become spaces (only an empty line gives a line break):

```yaml
# This is "for dom in a b; do rsync ... done": a shell syntax error, done is an argument of rsync
args: [sh, -c, "for dom in a b; do
                rsync ...
                done"]
```

Write the `;` separators (`rsync ... || exit $?; done`), or use a block scalar (`|`), which keeps the line breaks.

**`envs` and `ssh` in the command.** With `args: [ssh, host, ...]` on the local runner, `envs` and
`def_envs` are set for the local `ssh` process, and ssh does not pass them to the host. Use an [ssh
runner](runners.md#ssh-runners), or put the variables into the remote command.

**`for_vars` variables in inherited properties.** An `args_prefix`, `cwd` or `runner` next to a `for_vars` cannot use
the `for_vars` variables: set them in the repeated sub-nodes (see [where the values are
calculated](variables.md#where-the-values-are-calculated)).

**The default `cwd` of an ssh runner** is the home directory of the user on the host, not the directory of runtree.
