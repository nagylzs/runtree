# Command line

## runtree

```
runtree [OPTIONS] TREE_FILE
```

Loads the tree file and runs it in the GUI. Without errors in the tree, the window opens and the scheduler starts.

| Option | Description |
|--------|-------------|
| `-v`, `--verbose` | log the information messages (the events of the tree) on stderr |
| `-d`, `--debug` | log the debug messages too |
| `--log-format=text\|json` | the format of the log on stderr (`text` by default) |
| `--version` | print the version, and exit |
| `--check` | only check the tree file and the files it includes, and exit (see [checking](../tree-files.md#checking-a-tree-file)) |
| `--schema` | print the JSON Schema of tree files, and exit (see [editors](../editors.md)) |
| `--appearance=system\|dark\|light` | the color scheme: of the desktop (`system`, dark when it is not known), dark or light; it overrides the setting of the menu for this run (see [appearance](../gui.md#appearance)) |
| `--buttons=auto\|text\|icons` | the operation buttons of the selected node: icons and texts, only icons when the texts do not fit (`auto`), always with texts, or only icons; it overrides the setting of the menu for this run (see [operations](../gui.md#operations)) |
| `--exit-on-finish` | exit 10 seconds after the root node is finished, unless **Stay open** is pressed; the exit code tells how the tree ended (see [closing runtree](../gui.md#closing-runtree)) |
| `--max-depth=N` | the maximum depth of the tree, and of the includes (30 by default) |
| `--runner=ADDRESS` | the runner of the nodes that do not specify one (`local` by default), see [runners](../runners.md#the-default-runner) |
| `--rtrunner-dir=DIR` | a directory of `rtrunner-<goos>-<goarch>` binaries to upload to the hosts of ssh runners, instead of the embedded ones (also `RUNTREE_RTRUNNER_DIR`) |
| `--no-ssh-share` | do not share one ssh connection for each host |
| `--lock=FILE` | lock FILE while the tree runs; another runtree with the same lock file exits with 75 (see [lock files](../practice.md#running-a-tree-once-at-a-time); the `lock` property of the root node does the same) |
| `--shared-lock=FILE` | lock FILE shared while the tree runs: the runs with a shared lock on it run at the same time, a run with `--lock` (or `lock`) on it and they exclude each other, with exit code 75 (see [a shared lock](../practice.md#a-shared-lock); the `shared_lock` property of the root node does the same) |
| `--var=NAME=VALUE` | set a variable of the root node, it has to be in its `vars` or `def_vars`; a boolean, a number or a list is read as YAML; it can be given several times (see [variables from the command line](../variables.md#variables-from-the-command-line)) |
| `--vars-file=FILE[#POINTER]` | set the variables of the root node from a YAML or JSON file: the keys of its top level object, or of the object that the JSON Pointer selects (`settings.yml#/deploy`); it can be given several times, `--var` wins (see [variables from a file](../variables.md#variables-from-a-file)) |
| `--log-db=FILE` | save the events and the terminal output in an SQLite database (see [saving the log](../logging.md#saving-the-log)) |
| `--user=NAME` | the name of the person who runs the tree, instead of the user name, in the lock file and in the log database (also `RUNTREE_USER`, see [several persons with one account](../practice.md#several-persons-with-one-account)) |
| `--thaw=NODE` | thaw a node that is frozen in the tree file (`status: frozen`, e.g. an approval gate) before the run: its id, title or path; it can be given several times (see [frozen nodes](../execution.md#frozen-nodes)) |
| `--show-runs` | list the runs of the `--log-db` database, and exit |
| `--show-events` | print the events of a run of the `--log-db` database, and exit |
| `--show-output=NODE` | print the terminal output of a node (id, title or path) from the `--log-db` database, and exit |
| `--run=ID` | the run for `--show-events` and `--show-output` (the last one by default) |
| `--start=N` | the start of the node for `--show-output`, 2 for the first re-run... (the last one by default) |
| `--cpu-profile=FILE` | write a CPU profile to FILE (for developers) |
| `--mem-profile=FILE` | write a memory profile to FILE when runtree exits (for developers) |
| `--net-profile-port=PORT` | serve live profiles on `http://localhost:PORT/debug/pprof/` (for developers) |
| `-h`, `--help` | show the options |

Exit codes: 0 when the window was closed, 1 when the tree or the command line has errors, 75 when the lock file is
locked, 143 on SIGTERM. With `--exit-on-finish`: 0 when the root node is Success, 2 when it is Failed, 3 when the
window was closed before it finished.

## runtree-headless

```
runtree-headless [OPTIONS] TREE_FILE
```

Runs the tree without the GUI, unattended (see [running without the GUI](../headless.md)): the terminal output of the
nodes goes to stdout, the events and the summary at the end to stderr.

| Option | Description |
|--------|-------------|
| `-v`, `--verbose` | log the information messages of runtree-headless itself too (the events of the tree are always logged) |
| `-d`, `--debug` | log the debug messages too, also the ones of the tree |
| `--log-format=text\|json` | the format of the events and of the log on stderr (`text` by default) |
| `--version` | print the version, and exit |
| `--check` | only check the tree file and the files it includes, and exit |
| `--max-depth=N` | the maximum depth of the tree, and of the includes (30 by default) |
| `--runner=ADDRESS` | the runner of the nodes that do not specify one (`local` by default) |
| `--rtrunner-dir=DIR` | a directory of `rtrunner-<goos>-<goarch>` binaries to upload to the hosts of ssh runners (also `RUNTREE_RTRUNNER_DIR`) |
| `--no-ssh-share` | do not share one ssh connection for each host |
| `--lock=FILE` | lock FILE while the tree runs; another runtree with the same lock file exits with 75 (the `lock` property of the root node does the same) |
| `--shared-lock=FILE` | lock FILE shared while the tree runs: the runs with a shared lock on it run at the same time, a run with `--lock` on it and they exclude each other (see [a shared lock](../practice.md#a-shared-lock); the `shared_lock` property of the root node does the same) |
| `--var=NAME=VALUE` | set a variable of the root node, it has to be in its `vars` or `def_vars`; it can be given several times (see [variables from the command line](../variables.md#variables-from-the-command-line)) |
| `--vars-file=FILE[#POINTER]` | set the variables of the root node from a YAML or JSON file, or from the object that the JSON Pointer selects in it; it can be given several times, `--var` wins (see [variables from a file](../variables.md#variables-from-a-file)) |
| `--log-db=FILE` | save the events and the terminal output in an SQLite database (`runtree --show-*` reads it) |
| `--user=NAME` | the name of the person who runs the tree, instead of the user name, in the lock file and in the log database (also `RUNTREE_USER`) |
| `--thaw=NODE` | thaw a node that is frozen in the tree file (`status: frozen`, e.g. an approval gate) before the run: its id, title or path; it can be given several times (see [approval gates](../headless.md#approval-gates)) |
| `--output=all\|failed\|none` | the terminal output of the nodes on stdout: `all` (the default), `failed` (only of the nodes that fail, when they fail), or `none` (see [output](../headless.md#output)) |
| `-h`, `--help` | show the options |

Exit codes: 0 when the root node is Success, 1 when the tree or the command line has errors, 2 when the root node is
Failed, 3 when the run stopped (nothing runs, and nothing can be started), 75 when the lock file is locked, 130 on
SIGINT, 143 on SIGTERM (see [exit codes](../headless.md#exit-codes)).

## runtree-tui

```
runtree-tui [OPTIONS] TREE_FILE
```

Runs the tree in a text terminal (see [the text mode interface](../tui.md)).

| Option | Description |
|--------|-------------|
| `-v`, `--verbose` | log the information messages (the events of the tree) too; the log is printed on stderr at the exit (without `-v` only the errors), or at once when stderr is redirected |
| `-d`, `--debug` | log the debug messages too |
| `--log-format=text\|json` | the format of the log on stderr (`text` by default) |
| `--version` | print the version, and exit |
| `--check` | only check the tree file and the files it includes, and exit |
| `--focus-key=KEY` | the key that moves between the tree and the terminal (`ctrl+g` by default): `f1`-`f12`, or `ctrl+` with a letter or `]`, `\`, `^`, `_` (not `c`, `h`, `i`, `j`, `m`) |
| `--no-mouse` | do not use the mouse, so that it selects text as without `runtree-tui` (the `m` key turns it on and off) |
| `--exit-on-finish` | exit 10 seconds after the root node is finished, unless a key is pressed; the exit code tells how the tree ended |
| `--max-depth=N` | the maximum depth of the tree, and of the includes (30 by default) |
| `--runner=ADDRESS` | the runner of the nodes that do not specify one (`local` by default) |
| `--rtrunner-dir=DIR` | a directory of `rtrunner-<goos>-<goarch>` binaries to upload to the hosts of ssh runners (also `RUNTREE_RTRUNNER_DIR`) |
| `--no-ssh-share` | do not share one ssh connection for each host |
| `--lock=FILE` | lock FILE while the tree runs; another runtree with the same lock file exits with 75 (the `lock` property of the root node does the same) |
| `--shared-lock=FILE` | lock FILE shared while the tree runs: the runs with a shared lock on it run at the same time, a run with `--lock` on it and they exclude each other (see [a shared lock](../practice.md#a-shared-lock); the `shared_lock` property of the root node does the same) |
| `--var=NAME=VALUE` | set a variable of the root node, it has to be in its `vars` or `def_vars`; it can be given several times (see [variables from the command line](../variables.md#variables-from-the-command-line)) |
| `--vars-file=FILE[#POINTER]` | set the variables of the root node from a YAML or JSON file, or from the object that the JSON Pointer selects in it; it can be given several times, `--var` wins (see [variables from a file](../variables.md#variables-from-a-file)) |
| `--log-db=FILE` | save the events and the terminal output in an SQLite database (`runtree --show-*` reads it) |
| `--user=NAME` | the name of the person who runs the tree, instead of the user name, in the lock file and in the log database (also `RUNTREE_USER`) |
| `--thaw=NODE` | thaw a node that is frozen in the tree file before the run: its id, title or path; it can be given several times (see [frozen nodes](../execution.md#frozen-nodes)) |
| `-h`, `--help` | show the options |

Exit codes: 0 when you quit, 1 when the tree or the command line has errors, or when it is not started in a terminal, 75
when the lock file is locked, 129 on SIGHUP or when its terminal is gone, 143 on SIGTERM. With `--exit-on-finish`: 0 when the root node is Success, 2
when it is Failed, 3 when you quit before it finished.

## rtrunner

```
rtrunner [OPTIONS]
```

The runner daemon: it listens on a TCP port, and runs the commands of the runtrees that connect to it (see
[rtrunner daemons](../runners.md#rtrunner-daemons)). The connections are not authenticated.

| Option | Description |
|--------|-------------|
| `-l`, `--listen=ADDRESS` | listen on ADDRESS (`:5000` by default: port 5000 on all interfaces) |
| `--stdio` | serve one runtree connection on stdin and stdout, then exit (ssh runners start it like this) |
| `--check-sha256=HEX` | check that the SHA-256 of the executable is HEX, then exit (after an upload) |
| `-v`, `--verbose` | log the information messages |
| `-d`, `--debug` | log the debug messages too |
| `--log-format=text\|json` | the format of the log on stderr |
| `--version` | print the version, and exit |
| `-h`, `--help` | show the options |

## runtree-lsp

```
runtree-lsp [--stdio] [--version]
```

The language server: it speaks the Language Server Protocol on stdin and stdout (see [editors](../editors.md)).
`--stdio` is accepted for the editors that pass it, `--version` (`-V`) prints the version.

## Environment variables

| Variable | Used for |
|----------|----------|
| `RUNTREE_RTRUNNER_DIR` | the same as `--rtrunner-dir` |
| `RUNTREE_USER` | the same as `--user` (the option wins) |
| `GTK_THEME` | the GTK theme of the GUI, e.g. `Adwaita:dark` |
| `GDK_SCALE` | the scale of the GUI, e.g. 2 on a HiDPI screen |
| `GSK_RENDERER` | the renderer of GTK; runtree uses `cairo` when it is not set, it is much faster on an X server without a GPU (see [a remote or virtual X server](../getting-started.md#a-remote-or-virtual-x-server)), e.g. `ngl` or `vulkan` for the GPU renderers of GTK |
| `XDG_RUNTIME_DIR` | the directory of the shared ssh connections (`$XDG_RUNTIME_DIR/runtree`) |

## Files

| File | What it is |
|------|------------|
| `~/.cache/runtree/rtrunner-<sha256>` | on the hosts of managed ssh runners: the uploaded `rtrunner` |
| `$XDG_RUNTIME_DIR/runtree/` | on the machine of runtree: the sockets of the shared ssh connections |
