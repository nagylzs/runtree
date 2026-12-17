// Package tui is the text mode frontend of runtree (runtree-tui): the tree, and the terminal of the selected node. The
// logic that it shares with the GUI is in internal/nodeview, the terminal emulator is internal/vterm.
package tui

import (
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-isatty"
	"github.com/nagylzs/runtree/internal/app"
	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/logdb"
	"github.com/nagylzs/runtree/internal/logging"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
)

// Run runs the tree of fileArg on the terminal that runtree-tui was started in, and returns the exit code.
func Run(args config.TUICLIArgs, fileArg string) int {
	focusKey, err := CheckFocusKey(args.FocusKey)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "--focus-key: "+err.Error())
		return 1
	}
	if err := app.SetUser(args.User); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "--user: "+err.Error())
		return 1
	}
	runner.SetBinaryDir(args.RtrunnerDir)
	runner.SetSSHShare(!args.NoSSHShare)
	tree, fullFilePath, warnings, err := app.LoadTree(fileArg, args.Runner, args.MaxDepth)
	if err != nil {
		return loadError(err)
	}
	if args.Check {
		app.PrintCheck(fileArg, tree, warnings)
		return 0
	}
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		_, _ = fmt.Fprintln(os.Stderr, "runtree-tui needs a terminal; runtree-headless runs a tree without one")
		return 1
	}
	release, err := app.LockTree(args.Lock, tree, fullFilePath)
	if err != nil {
		return loadError(err)
	}
	defer release()

	// the log would be written over the screen: it is printed at the end, unless stderr is redirected
	var held *heldLog
	if isatty.IsTerminal(os.Stderr.Fd()) {
		held = &heldLog{}
		level := slog.LevelError // the user saw the events (e.g. a failed node) on the screen
		if args.Debug {
			level = slog.LevelDebug
		} else if args.Verbose {
			level = slog.LevelInfo
		}
		slog.SetDefault(slog.New(logging.NewHandler(held, level, args.LogFormat)))
		defer held.print(os.Stderr)
	}

	m := newModel(tree, focusKey, args.ExitOnFinish)
	m.noMouse = args.NoMouse
	var output rt.OutputRecorder = m.terms
	if args.LogDB != "" {
		var db *logdb.DB
		db, err = app.OpenLogDB(args.LogDB, fullFilePath, tree)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "could not open the log database: "+err.Error())
			return 1
		}
		defer app.CloseLogDB(db)
		tree.SetLogHandler(logging.Multi(slog.Default().Handler(), db.Handler()))
		output = app.Recorders{m.terms, app.LogDBRecorder(db)}
	} else {
		tree.SetLogHandler(slog.Default().Handler())
	}
	tree.SetOutputRecorder(output)
	tree.SetTerminalHelper(m.terms)
	tree.SetNoTerminal()
	if len(args.Thaw) > 0 {
		tree.Lock("--thaw")
		err := tree.ThawGates(true, args.Thaw)
		tree.UnLock()
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "--thaw: "+err.Error())
			return 1
		}
	}

	setProcessEnv()
	p := tea.NewProgram(m, tea.WithoutSignalHandler())
	stopSignals := handleSignals(p, os.Stdin.Fd())
	defer stopSignals()
	_, err = p.Run()
	app.StopRunning(tree) // nothing is left when it ended normally
	if held != nil {
		held.print(os.Stderr)
	}
	if m.exitCode != 0 { // a signal: the terminal may be gone, then err is about that
		return m.exitCode
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "runtree-tui: "+err.Error())
		return 1
	}
	tree.RLock("tui summary")
	defer tree.RUnlock()
	_, _ = fmt.Fprintln(os.Stderr, summary(tree, m.stopped))
	if args.ExitOnFinish {
		return app.FinishExitCode(tree.Root.Status)
	}
	return 0
}

// summary tells how the run ended, e.g. "Deploy: not finished (3 failed, 1 paused, 2 stopped by quitting)". The processes
// have exited, so it does not tell the status of an unfinished root (it may be Running). The nodes in stopped ran when
// runtree-tui started to quit: they are counted as stopped, not as failed, unless they succeeded anyway. It must be called with the
// tree locked.
func summary(tree *rt.Tree, stopped []*rt.Node) string {
	counts := tree.UnfinishedRunCounts(true)
	quit := 0
	for _, n := range stopped {
		if n.Status != rt.StatusSuccess && counts[n.Status] > 0 {
			counts[n.Status]--
			quit++
		}
	}
	s := oneLine(tree.Root.DisplayLabel()) + ": "
	if rt.StatusFinished(tree.Root.Status) && quit == 0 {
		s += rt.StatusName(tree.Root.Status)
	} else {
		s += "not finished"
	}
	var parts []string
	for st := rt.StatusWaiting; st <= rt.StatusPaused; st++ {
		if n := counts[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ToLower(rt.StatusName(st))))
		}
	}
	if quit > 0 {
		parts = append(parts, fmt.Sprintf("%d stopped by quitting", quit))
	}
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

// loadError prints the error of loading or locking the tree, and returns the exit code
func loadError(err error) int {
	if code := app.PrintLoadError(err); code != 0 {
		return code
	}
	_, _ = fmt.Fprintln(os.Stderr, err.Error())
	return 1
}

// setProcessEnv describes the terminal of the local processes to them: it is the one of internal/vterm, not the one that
// runtree-tui runs in (e.g. TERM=tmux-256color, or linux)
func setProcessEnv() {
	runner.SetEnv("TERM", "xterm-256color")
	runner.SetEnv("COLORTERM", "truecolor")
	for _, name := range []string{"TERM_PROGRAM", "TERM_PROGRAM_VERSION", "VTE_VERSION"} {
		runner.HideEnv(name)
	}
}

// handleSignals quits on the signals. Ctrl+C is not a signal here, it is a key. SIGINT from another process asks for
// the confirmation; SIGTERM and SIGHUP (the terminal was closed, or the ssh connection is gone) do not. A second SIGTERM
// exits at once; not a second SIGHUP, because a closed terminal may send more than one.
//
// When the terminal (tty) is closed, only the leader of the session gets SIGHUP: if that is a shell that traps or ignores
// it and waits for runtree-tui, then runtree-tui gets none. So the terminal is watched too, see watchTerminal.
func handleSignals(p *tea.Program, tty uintptr) (stop func()) {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	stopWatch := watchTerminal(tty, terminalCheckInterval, func() { ch <- syscall.SIGHUP })
	go func() {
		stopping := false
		for sig := range ch {
			if sig == os.Interrupt {
				p.Send(quitMsg{})
				continue
			}
			code := 1
			if s, ok := sig.(syscall.Signal); ok {
				code = 128 + int(s)
			}
			if stopping {
				if sig == syscall.SIGTERM {
					os.Exit(code)
				}
				continue
			}
			stopping = true
			slog.Warn("terminated, exiting", "signal", sig.String())
			go p.Send(stopMsg{code})
		}
	}()
	return func() {
		stopWatch()
		signal.Stop(ch)
	}
}

// ignoredKey tells if a key must be dropped. On Windows, the input library reports every press of Shift, Ctrl and AltGr
// as Ctrl+Space (https://github.com/charmbracelet/ultraviolet/pull/184), so Ctrl+Space cannot be typed there.
func ignoredKey(k tea.KeyPressMsg) bool {
	return runtime.GOOS == "windows" && k.Code == tea.KeySpace && k.Mod == tea.ModCtrl
}
