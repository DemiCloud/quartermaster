package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/hook"
	"github.com/demicloud/quartermaster/internal/install"
	"github.com/demicloud/quartermaster/internal/paths"
	"github.com/demicloud/quartermaster/internal/policy"
)

func settingsDefault() string {
	if p := os.Getenv("QM_SETTINGS"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

func stateDefault() string { return paths.State() }

// installOps are the hooks qm adds to settings.json.
func installOps(bin string) []install.Op {
	return []install.Op{
		{Event: "PreToolUse", Matcher: "Agent", Command: bin + " hook pretool-agent"},
		{Event: "PreToolUse", Matcher: "Edit|Write", Command: bin + " hook pretool-edit"},
		{Event: "PreToolUse", Matcher: "Bash", Command: bin + " hook pretool-bash"},
		{Event: "PreToolUse", Matcher: "Read|Edit|Write", Command: bin + " hook pretool-file"},
		{Event: "PostToolUse", Matcher: "Agent|Bash", Command: bin + " hook posttool"},
		{Event: "PostToolUse", Matcher: "Edit|Write", Command: bin + " hook go-fmt"},
		{Event: "PermissionDenied", Command: bin + " hook permission-denied"},
		{Event: "UserPromptSubmit", Command: bin + " hook autonomous-start"},
		{Event: "Stop", Command: bin + " hook autonomous-stop"},
		{Event: "Stop", Command: bin + " hook checkpoint-stop"},
		{Event: "Stop", Command: bin + " hook go-check"},
		{Event: "SessionStart", Matcher: "clear", Command: bin + " hook session-handoff --wake", Wake: true},
		{Event: "SessionStart", Matcher: "compact", Command: bin + " hook session-handoff"},
	}
}

func runInstall(cmd string, args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet(cmd, pflag.ContinueOnError)
	fs.SetOutput(errw)
	dry := fs.BoolP("dry-run", "n", false, "show changes, write nothing")
	settings := fs.String("settings", settingsDefault(), "settings.json path")
	state := fs.String("state", stateDefault(), "state directory")
	fs.Usage = func() {
		switch cmd {
		case "install":
			fmt.Fprintln(errw, "qm install - add qm hooks to settings.json")
			fmt.Fprintln(errw, "usage: qm install [-n] [--settings PATH] [--state DIR]")
		case "uninstall":
			fmt.Fprintln(errw, "qm uninstall - remove only what qm installed")
			fmt.Fprintln(errw, "usage: qm uninstall [-n] [--settings PATH] [--state DIR]")
		default:
			fmt.Fprintln(errw, "qm doctor - compare settings.json with the install manifest")
			fmt.Fprintln(errw, "usage: qm doctor [--settings PATH] [--state DIR]")
		}
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	var res *install.Result
	var err error
	switch cmd {
	case "install":
		bin, e := os.Executable()
		if e != nil {
			fmt.Fprintln(errw, "qm:", e)
			return 1
		}
		res, err = install.Install(*settings, *state, installOps(bin), time.Now(), *dry)
	case "uninstall":
		res, err = install.Uninstall(*settings, *state, *dry)
	case "doctor":
		return runDoctor(*settings, *state, out, errw)
	}
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	prefix := ""
	if *dry {
		prefix = "(dry run) "
	}
	for _, c := range res.Changes {
		fmt.Fprintln(out, prefix+c)
	}
	for _, n := range res.Notes {
		fmt.Fprintln(out, "note: "+n)
	}
	return 0
}

func runDoctor(settings, state string, out, errw io.Writer) int {
	pol, perr := policy.Load(policy.DefaultPath())
	if perr != nil {
		pol = policy.Default()
	}
	rc := printChecks(out, policyChecks(pol, perr, hook.DefaultMarkerDir(), dlog.DefaultPath(), time.Now()))
	fs, err := install.Doctor(settings, state)
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	if fs == nil {
		fmt.Fprintln(out, "not installed")
		return rc
	}
	for _, f := range fs {
		bin := strings.Fields(f.Entry.Command)
		note := ""
		if len(bin) > 0 {
			if _, err := os.Stat(bin[0]); err != nil {
				note = " (binary not found)"
				rc = 1
			}
		}
		if f.Status != "ok" {
			rc = 1
		}
		fmt.Fprintf(out, "%-8s %s %q: %s%s\n", f.Status, f.Entry.Event, f.Entry.Matcher, f.Entry.Command, note)
	}
	return rc
}
