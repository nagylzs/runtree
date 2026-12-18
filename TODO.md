What is planned, and what is known to be missing. Checked against the code on 2026-12-18 (v0.4.0): the finished items
were removed, they are in the documentation (docs/) and in the git history of this file.

# The tree and the scheduler

* an "if" node: a node that runs a command first, and its sub-nodes run or not depending on the result, decided while
  the tree runs. (The [`if` property](docs/expressions.md) is not this: it is an expression that is decided when the
  tree is loaded.)
* `load` nodes, custom nodes (create, change and delete sub-nodes on the fly)
* a strict mode: an option to make the undefined variable warnings errors
* deadlock detectors for locks and for dependencies (`runtree-headless` stops when nothing can go on; the GUI shows
  "stopped: 1 paused, 1 frozen" on a running seq or par node that waits for paused or frozen nodes, but not the nodes
  that block each other; two runs that wait for each other's lock files are not detected either, `lock_timeout` is the
  way out)
* the default of on_error from a command line option (runtree-headless already fails the nodes that would pause)
* `success_exit_codes` allows 0-255 only: Windows programs exit with larger codes too (e.g. msiexec 3010, "a reboot is
  needed"), and a status code like 0xC000013A
* allow a run node with empty `args` when `args_prefix` is not empty (`parser.go` `SelfCheck`)
* recursive manual operations: allow them when they are allowed on the child nodes (`op.go` `PerformOp`)
* signals for a subtree with different runners: **All** sends a signal to every node of a subtree, and a runner that
  cannot send it (e.g. SIGTERM on Windows) reports an error for its node; the menu could show only the signals that the
  runners of the subtree can send
* extra actions for paused nodes to deal with siblings: cancel siblings, freeze siblings, thaw siblings (very low
  priority, it can be done on the parent)
* less friction in the tree files: avoid duplicating the inventory through the `runner` of each node; make it easy for
  a leaf node to call an existing Ansible playbook or script

# Expressions and variables

* `for_vars` with lists of objects (step 3 of docs/design/expressions.md)
* variables of any type in `{name}` (numbers converted to strings with their source text, e.g. `1.10`); expressions can
  use them already (`string(vars.port)`)
* variables from outside, the next steps ("Later" in docs/design/locks-and-vars.md): objects as the values of
  variables (for expressions only), loading a vars file inside the tree (`vars_file`), declared parameters that the GUI
  and the TUI can ask for

# Locks

* maybe `--lock-wait [DURATION]`: wait for the lock of the tree (`--lock`, the `lock` property) instead of exit code 75,
  for queued CI runs. A `file:` lock on the root node waits already (`lock_timeout`).
* remote locks, held by an rtrunner on a host, so that runtrees on different machines (e.g. on the laptops of several
  users) do not run the same tree, or use the same hosts, at the same time. E.g. a `lock` property with a runner and a
  path; the rtrunner holds the flock while the connection is open, so it is released when runtree or the connection is
  gone. (The `file:` locks and `shared_lock` work between the runs on one machine.)
* the lock files of the nodes, `shared_lock`, `--var` and `--vars-file` (v0.4.0) were not tried by hand on macOS (the
  CI runs their tests there), on a real Windows (the tests ran under wine), and in the GUI (the TUI was checked)

# Runners

The `local`, `host:port` and `ssh://` runners are described in docs/runners.md. Left:

* runner sessions that survive runtree: when the client disconnects (the GUI was closed or crashed, a network error),
  keep the process running and buffer its recent output, so that a restarted runtree can reattach to it
  (`rtrunner --attach ID`, like tmux/dtach). Now the runner terminates the process (SIGINT, then SIGTERM, then SIGKILL)
  when the client is gone. It needs a protocol change (bump `runner.Version`), a session registry on the runner, and
  restoring the node statuses. For the local runner it needs a detached runner process instead of the embedded one
  (`runtree-headless` keeps using the embedded runner, so a tree in CI stays a single command).
* managed ssh runners on Windows hosts: the OpenSSH server of Windows starts `cmd.exe` (or PowerShell), not `sh`, so the
  start and upload scripts do not work there (sftp for the upload?). `rtrunner.exe` with a path works
  (`ssh://user@host/C:/path/to/rtrunner.exe`).
* managed ssh runners on darwin/amd64 are not tested (also `uname -m` under Rosetta)
* maybe SIGHUP when the runner terminates a process, as a closed terminal does: quitting takes 12-22 s with an idle
  shell or vim, because they ignore SIGINT (and some SIGTERM)
* the log lines of the local runner have another format than the events in the stderr of runtree-headless
  (`Oct 21 08:25:24.500 WRN terminating runner=local ...` among `08:25:24 WARN ...`)

# GUI

* possibly a progress bar for each node, that shows the percentage of finished nodes (the properties of a seq or par
  node show its progress as text)
* a view that shows the total time and progress of the tree, and a graph of the processing speed? Maybe a graph of the
  number of nodes of a status, after choosing that status in the navigator. The ☰ menu (above the tree) would open
  these views.
* play a sound when a node goes paused
* the left pane in a list view needs about 300 logical px (the menu button, "Run nodes only", ☰), about 85 more while
  the numbers of the failed and the paused nodes are shown: when it is narrower, GtkPaned cuts its left part off, with
  the location buttons of the list. E.g. "Run nodes only" into the popover of the menu button, or a smaller minimum
  width of the left pane.
* a header row narrower than the 8 operation icons (about 260 px) is clipped
* the search of the navigator, maybe: Enter selects the first node found; `field:word` to search one field (e.g.
  `cwd:/srv`); the matching words highlighted in the rows
* the Log tab, maybe: filter by level or event, search; show the previous runs and their output from the log database
* a blinking text cursor costs CPU: with the focus in the search field, on a tree of 602 nodes, about 45% of a core
  more for `gtk-cursor-blink-timeout` (10 s) after each key or focus (Xvfb, 2026-11-01; 10-15% with
  `gtk-cursor-blink=false`). Not known why: maybe GTK fades the cursor (a frame at every tick during the blink), and
  each frame snapshots or diffs the whole window, the navigator's `gtk.Fixed` with all the rows included. Check it with
  the GTK inspector or sysprof, and whether a focused terminal (VTE's cursor) costs the same. Esc leaves the search
  field, so it stops at once there.
* maybe a `gtk.ListView` for the navigator, so that a big tree has widgets only for the rows on the screen
* resize cursor (<->) on the dividers of the panes. GTK 4 sets `col-resize` / `row-resize` on the handle of a
  `gtk.Paned` (`mainpaned.go` uses wide handles); check why it does not show (cursor theme? CSS of the handle?), and
  set it with `SetCursorFromName` if needed.
* appearance: high contrast (`prefers-contrast`, GTK 4.20), and maybe `@media (prefers-color-scheme)` instead of
  reloading the palette, when GTK 4.20 is common
* GTK command line parameters cannot be passed to the application (`gtkapplication.go` `RunApplication`)

# TUI

docs/tui.md "What is missing" lists what the users meet. Left:

* themes, configurable, or at least two predefined ones with a high contrast, for dark and for light backgrounds. Now
  one set of colors has to work on both (`style.go`). The theme could be an option (like `--appearance` of the GUI), or
  come from the background color that the terminal tells (OSC 11; not tested yet if it works on Windows).
* Windows is experimental until the input library (github.com/charmbracelet/ultraviolet) is fixed; both pull requests
  were still open on 2026-12-18:
  * pull request 184: every press of Shift, AltGr or Ctrl arrives as Ctrl+Space. Until then runtree-tui ignores
    Ctrl+Space on Windows (`ignoredKey`).
  * pull request 253 (ours): the characters that are not on the keyboard layout are dropped. `scripts/build.py` builds
    with a patched copy (`scripts/patches/ultraviolet.diff`, `scripts/patched.py`): remove the patch when a version
    with the fix is out.
* Windows: ConPTY wraps its screen again and repaints it when the window gets narrower, so some lines are lost
* the terminal emulator (`charm.land/cvt`, behind `internal/vterm`): no insert mode (`ESC [4h`) and no G1 character set
  (SO/SI); long lines are cut when the terminal gets narrower, not wrapped. cvt has pull requests for these.
* a node that writes without a pause (`yes`) used about 180% CPU in the prototype (the keys still arrived in about
  45 ms): measure it in runtree-tui
* small ideas, not decided: the log could tell the parent of the nodes that have the same title; "Freeze all" is
  offered when it changes nothing; the color of Frozen (bright magenta)

# Windows

`rtrunner`, `runtree-headless`, `runtree-tui` and `runtree-lsp` work on Windows 11 (docs/getting-started.md); the GUI
does not build there (VTE). Left, besides the Windows items of the other sections:

* the holder in the lock file is `DOMAIN\user@host` (os/user gives DOMAIN\user on Windows); `--user` replaces it
* `runtree-lsp` was tested with a scripted client that sends the URIs of VS Code (`file:///c%3A/...`), not with VS Code
  itself

# macOS

Everything builds and works on macOS (arm64, macOS 27; CI on `macos-15`). Left:

* gotk4 unrefs objects from its finalizers with `g_main_context_invoke`: rare, but it can hit the `pthread_rwlock` hang
  of macOS 27 (a contended lock hangs when the waiting threads get signals; the goroutines of runtree do not call GLib
  for this reason, `runOnMain`). Block the signals around it, or keep the objects referenced?
* not checked: middle click paste in the terminals (no middle button on the Mac that was used)

# Editors

* publish the VS Code extension (Marketplace, Open VSX); now it is installed from a `.vsix` (docs/editors.md)
* `runtree-lsp`: find the includes of an object (references)
* use the value kinds of the property table (`NodeProperties`) in the parser too (only the property names, the schema
  and the reference come from it now)

# Logging

* delete old runs from the log database (`--prune-log`?); compress the saved output

# Releases and packages

* Linux, the primary target: packages, e.g. an AUR package (Arch, Manjaro) and a `.deb` (Debian, Ubuntu). Now: the
  archives of the GitHub releases, and Homebrew on Linux (without the GUI).
* `homebrew-core`, when runtree is notable enough for it (now the tap `nagylzs/homebrew-runtree`)

# Visibility

Make runtree known and easy to try. Roughly in this order:

* a real example: an upgrade or a deployment runbook with gates, a password prompt and a remote host (example 11 is a
  rolling upgrade, but its commands only simulate the work)
* making it easy to contribute: CONTRIBUTING.md (the build, the tests, the three platforms), issue templates
* publishing the VS Code extension (see Editors)
* announcing it: a write-up (blog post), then Show HN, Reddit (r/devops, r/sysadmin, r/golang), lobste.rs; the awesome
  lists (awesome-go has requirements: tests, docs, Go Report Card)
* Linux packages and homebrew-core (see Releases and packages)
* the pitch: "`make -j` for ops, where every job is a terminal you can step into" (the tagline of the README). The
  combination that no mainstream tool covers (Ansible, CI DAGs, Rundeck/AWX, mprocs/overmind, tmux scripts): a seq/par
  tree with locks and dependencies, a live interactive terminal for each step, pause on error → fix by hand → resume,
  remote execution.

# Documentation and tests

* review the documentation as a whole
* tests of the GUI widgets: the logic is tested (the lists, the appearance, the row widths, the signal labels...), the
  widgets are not

# Code

From the TODO comments in the source:

* cache the rlock root after building the tree, instead of walking up the tree every time (`deplock.go`
  `getRLockRoot`)
* max_proc is checked in `findRunnable` for every node type; move it to `findRunnableRun` if a node type is added that
  does not start a process (`scheduler.go`)
* the initial pty size comes from `TerminalHelper.GetWinSize` while calculating the client args (`run.go`
  `calcClientArgs`, "looks nasty")
* a node without `rlocks` shares the set of its parent, not a copy (`vars.go` `calculate`: "is it a problem that it
  references to the same object?")

# Decided, not to do

* Not in the Mac App Store: its apps must use the App Sandbox, and the processes that a sandboxed app starts are
  sandboxed too (no access to the user's files, ssh keys and Homebrew tools), while runtree runs any command of the
  tree; App Review is wary of apps that run code that is not in them, and GTK, VTE and socat would have to be bundled
  in a signed `.app`. The users are sysadmins and developers, they install such tools with Homebrew.
* A Homebrew formula, not a cask: a cask installs a prebuilt `.app`, that needs a Developer ID signature and
  notarization.
* Homebrew on Linux installs runtree without the GUI: Homebrew's `gtk4` and `vte3` build there, but they would be a
  second GTK next to the desktop's.
* No `gtk.FlowBox` for the operation buttons of the header: it lines its lines up in columns, so it wrapped where one
  row would fit.
* Keep YAML for the tree files: a JSON Schema gives completion, hover and validation in the editors.
