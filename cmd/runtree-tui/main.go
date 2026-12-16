// runtree-tui runs a tree in a text terminal, see internal/tui and docs/tui.md
package main

import (
	"fmt"
	"os"

	"github.com/jessevdk/go-flags"
	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/logging"
	_ "github.com/nagylzs/runtree/internal/rtrunners" // the rtrunner binaries, with -tags rtrunners
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/runtree/internal/tui"
	"github.com/nagylzs/runtree/internal/version"
)

func main() {
	args := config.TUICLIArgs{RunArgs: config.RunArgs{MaxDepth: config.DefaultMaxDepth}}
	parser := flags.NewParser(&args, flags.Default)
	parser.Usage = "[OPTIONS] TREE_FILE"
	posArgs, err := parser.ParseArgs(os.Args)
	if err != nil {
		// go-flags has printed the help or the error already
		if flags.WroteHelp(err) {
			os.Exit(0)
		}
		os.Exit(1)
	}
	if args.ShowVersion {
		version.PrintVersion("runtree-tui")
		os.Exit(0)
	}
	if len(posArgs) != 2 {
		_, _ = fmt.Fprintf(os.Stderr, "Usage: runtree-tui [OPTIONS] TREE_FILE (runtree-tui --help lists the options)\n")
		os.Exit(1)
	}
	if _, err := runner.ParseAddress(args.Runner); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "--runner: "+err.Error())
		os.Exit(1)
	}
	logging.Setup(args.Verbose, args.Debug, args.LogFormat)
	os.Exit(tui.Run(args, posArgs[1]))
}
