// Command qm is the quartermaster CLI: hooks, stats and (later) MCP.
package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/hook"
	"github.com/demicloud/quartermaster/internal/stats"
	"github.com/demicloud/quartermaster/internal/version"
)

const usage = `qm - Claude Code orchestration control plane
usage: qm <command> [flags]

commands:
  hook pretool-agent   PreToolUse ladder check (stdin JSON)
  hook posttool        PostToolUse usage recorder (stdin JSON)
  stats                delegation report
  version              print version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, usage)
		return 2
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(out, version.Print())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	case "stats":
		return runStats(args[1:], out, errw)
	case "hook":
		return runHook(args[1:], in, out)
	}
	fmt.Fprint(errw, usage)
	return 2
}

func runStats(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("stats", pflag.ContinueOnError)
	fs.SetOutput(errw)
	days := fs.IntP("days", "d", 14, "window in days")
	byProject := fs.BoolP("project", "p", false, "per-project table")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm stats - delegation report")
		fmt.Fprintln(errw, "usage: qm stats [-d DAYS] [-p]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	ev, err := dlog.ReadAll(dlog.DefaultPath())
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	cutoff := time.Now().Add(-time.Duration(*days) * 24 * time.Hour).Unix()
	stats.Render(out, dlog.Since(ev, cutoff), *byProject)
	return 0
}

// runHook fails open: any error exits 0 with no output.
func runHook(args []string, in io.Reader, out io.Writer) int {
	if len(args) == 0 {
		return 0
	}
	inp, err := hook.ParseInput(in)
	if err != nil {
		return 0
	}
	switch args[0] {
	case "pretool-agent":
		if d := hook.LadderCheck(inp, hook.Markers{Dir: hook.DefaultMarkerDir(), Now: time.Now()}); d != nil {
			out.Write(d.JSON())
		}
	case "posttool":
		_ = hook.Record(inp, dlog.DefaultPath())
	}
	return 0
}
