# The text mode interface

`runtree-tui` runs a tree in a text terminal: the tree is on the left, the terminal of the selected node is on the
right, and you can type into it. It is the interactive program for the places without a desktop, e.g. a server that you
reach over ssh. It is a separate program, without GTK and VTE, and it does not need `socat`.

```bash
runtree-tui deploy.rt.yaml
```

```
▾ ● Deploy the shop              00:05│Shell Run
    ✓ Create the database          6ms│● Running PID=311217                         00:05
    ! Broken step                  2ms│bash-5.3$ stty size
  ▾ ● Web servers                00:05│19 71
      ● Shell                    00:05│bash-5.3$
      · Needs DNS                     │
    * DNS                             │
 TERMINAL  Ctrl+G back to the tree                                        ! 1 paused
```

It loads and runs the tree like `runtree`, with the same [options](reference/cli.md#runtree-tui) for the runners, the
lock file and the log database. Unlike [`runtree-headless`](headless.md), it has a user: a node with `on_error: paused`
waits for you.

It is new, and it does not have everything that the [GUI](gui.md) has. See [what is missing](#what-is-missing).

## The tree and the terminal

The keys go either to the tree or to the terminal. **Ctrl+G** moves between them; while you are in the terminal, the
status line shows `TERMINAL`, and every other key goes to the process, Ctrl+C too. When the process has exited, the
status line shows `EXITED`, Esc goes back to the tree too, and `s` [saves the terminal](#saving-a-terminal). The other
keys do nothing then, so that a key that comes too late is not a command of the tree.

| Key in the tree | What it does |
|-----------------|--------------|
| ↑ ↓, `k` `j` | select a node |
| Home, End | the first and the last node |
| Ctrl+B, Ctrl+F | a page up and down |
| ← →, `h` `l` | collapse and expand; ← on a collapsed node selects its parent |
| Enter, Ctrl+G | type into the terminal of the node; Enter expands or collapses a node without a terminal |
| `o`, Space | the [operations](gui.md#operations) that are allowed on the node now |
| Tab, Shift+Tab, `1`-`6` | the [details](#the-details) of the node: properties, log, description, variables |
| `/` | [search](#the-search-and-the-lists) the nodes |
| `v` | the lists by status |
| `!`, `x` | the list of the paused nodes, of the failed nodes; once more: back to the tree |
| Esc | back to the terminal from the details, then to the whole tree from a search or a list |
| PgUp, PgDn | scroll the terminal or the details (while you are in the terminal: Shift+PgUp, Shift+PgDn) |
| `m` | give the [mouse](#the-mouse) back to your terminal, e.g. to select text; once more: use it here again |
| `z` | full screen: the terminal of the node without the tree, or both again. Ctrl+G shows the tree in the whole window; windows narrower than 60 columns always work like this |
| `?`, F1 | the list of the keys (↑ ↓ scroll it) |
| `q`, Ctrl+C | quit |

If the programs in your terminals need Ctrl+G, choose another key, e.g. `--focus-key f12`.

The mark before a node is its status: `·` Waiting, `*` Frozen, `●` Running, `✓` Success, `✗` Failed, `-` Skipped, `!`
Paused. The right end of the status line counts the failed and the paused nodes. A node that has no terminal (a `seq`, a
`par`, or a node that was not started) shows its properties in the place of it.

Pasting text with line breaks asks for confirmation first, with a preview: pasted into a shell, it can run commands. `y`
pastes it, Enter does not, so that an Enter right after pasting does not confirm it. The control characters of a pasted
text are dropped.

A terminal keeps the last 10000 lines. The processes get `TERM=xterm-256color` on the local runner, whatever terminal
`runtree-tui` runs in.

## Saving a terminal

After the process has exited, `s` in its terminal saves the text into a file: the screen and the history, without the
colors. It asks for the name of the file, and offers one with the title of the node and the time, in the directory
where `runtree-tui` was started. An existing file is never overwritten; `s` offers the name again when saving failed.

The text is what the terminal shows: lines longer than its width are broken, and only about the last 10000 lines are
kept. To save the whole output of every node, use [`--log-db`](logging.md).

## The mouse

- A click selects a node, and one on its arrow (`▸` `▾`) expands or collapses it. The wheel scrolls the tree.
- A click into the terminal moves the focus there. A program that uses the mouse (e.g. `htop`, or vim with `mouse=a`)
  gets the clicks and the wheel; for the others the wheel scrolls the history of the terminal, or sends the arrow keys
  to a full screen program like `less`.
- The names of the [details](#the-details), the items of the menus, and the numbers of the failed and the paused nodes
  in the status line can be clicked too (a second click on a number goes back to the tree).
- The status line is a menu: its items do the same as their keys. In the terminal `Ctrl+G z` means two keys, one after
  the other: Ctrl+G leaves the terminal, then `z` is a command again.

While `runtree-tui` uses the mouse, most terminals select text only with Shift (Option in some terminals on macOS). `m`
turns the mouse off and on, and with `--no-mouse` it is off at the start.

In Windows Terminal, Shift+drag selects whole lines of the window, so the tree too; Shift+Alt+drag selects a rectangle,
e.g. only the terminal, and Shift+right click copies it. After `m` these work without Shift.

## The details

Tab goes through what is known about the selected node, in the place of its terminal: the terminal, the properties, the
log, the description, the variables (`vars`) and the environment variables (`envs`) that it sets, as the
[tabs of the GUI](gui.md#the-selected-node). `1`-`6` choose one of them at once.

- The tab stays when you select another node, so you can go through the tree and compare e.g. the properties.
- The properties show what is important, `a` shows all of them.
- The log has the [events](logging.md#events) of the node and the nodes below it. It follows its end until you scroll
  up with PgUp; scroll down to the end to follow it again.
- Esc goes back to the terminal, and Enter types into it.

## The search and the lists

`/` searches the nodes while you type, with the words of the [search of the GUI](gui.md#the-tree): `upgrade web -web3`
finds the nodes that have "upgrade" and "web" but not "web3", in their titles, command lines, ids and so on. The tree
shows the nodes found with their parents, which are faded. Enter keeps the result and gives the keys back to the tree,
Esc clears the search.

`v` lists the nodes in a status (or the blocked ones), with their numbers; the search works in the lists too. The rows
show the parent of each node (`upgrade  in web01`), and `v`, then `o` adds the seq and par nodes to the lists.

A node that leaves the list stays selected, e.g. when you run a failed node again: you still see its terminal, and ↓
selects the next one in the list. Esc goes back to the whole tree, at the selected node; so does Enter on a node that has
no terminal.

## Operations

`o` lists the operations that are allowed on the selected node, with a key for each. The ones with an upper case key are
for all the nodes below it, like the **All** button of the GUI. When Re-run or Reset takes back
[resources](coordination.md) that other nodes may need, it asks which ones; Enter cancels it there.

## Quitting

When there are unfinished nodes, `q` asks for the result of an addition, so that you do not quit by accident. Then the
running processes are terminated as in the [GUI](gui.md#closing-runtree): SIGINT, SIGTERM after 10 seconds, SIGKILL after
10 more. The status line shows which ones it waits for, and for how long. The last line in the terminal tells how the run ended, e.g.
`Deploy: not finished (2 failed, 1 paused, 3 stopped by quitting)`: the last ones ran when you quit.

| Signal | What it does |
|--------|--------------|
| SIGINT (from another process) | asks, like `q` |
| SIGTERM | quits without asking (exit code 143), a second one exits at once |
| SIGHUP: the terminal was closed, or the ssh connection is gone | quits without asking (exit code 129) |

It also quits like on SIGHUP, within about a second, when the terminal is gone but no signal came: a shell script that
started `runtree-tui` can get the signal instead of it.

So **start it in `tmux` or `screen` when the tree must survive a lost ssh connection.**

With `--exit-on-finish` it exits 10 seconds after the root node is finished, unless you press a key, and the exit code
tells how the tree ended, like the one of the [GUI](gui.md#closing-runtree).

The messages of the log would be written over the screen, so they are printed when it exits: only the errors, or with
`-v` all the events of the tree (the last 64 kB). To keep all of them, redirect stderr: `runtree-tui -v deploy.rt.yaml
2>runtree.log`.

## What is missing

- Copying text: the selection is the one of the terminal that you use, so it takes the tree next to the terminal too
  (unless it can select a rectangle, or you press `z` in the tree to see only the terminal).
- A few rare sequences in the terminals: the insert mode (`ESC [ 4 h`) and the second character set (SO and SI). When the
  window gets narrower, the long lines that are already there are cut, not wrapped.
- **Windows is experimental.** Ctrl+Space cannot be typed (the input library reports every press of Shift, Ctrl and
  AltGr as Ctrl+Space, so it is ignored), and some lines are lost when the window gets narrower. In a
  `runtree-tui` that was built with a plain `go build` or `go install`, **characters that are not on your keyboard layout
  are lost when you type or paste them**, without a warning: e.g. `–`, `„` `”`, `→`, `²` and emoji on a Hungarian
  keyboard. `scripts/build.py` builds it with the fix (see [Development](development.md#building)).
