package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/hook"
)

// pretoolDecide runs the deny rules of a pretool hook. known is false for
// any other hook name. It is shared by runHook and simulate.
func pretoolDecide(name string, inp hook.Input, readsDir string) (d *hook.Decision, bypassed, known bool) {
	switch name {
	case "pretool-agent":
		d, bypassed = hook.LadderDecide(inp, markers())
	case "pretool-bash":
		d, bypassed = hook.BuiltinDecide(inp.Command())
	case "pretool-file":
		d, bypassed = hook.ReadsDecide(inp, hook.Reads{StateDir: readsDir})
	default:
		return nil, false, false
	}
	return d, bypassed, true
}

// hookForTool maps a tool name to the pretool hook that screens it.
func hookForTool(tool string) string {
	switch tool {
	case "Bash":
		return "pretool-bash"
	case "Agent", "Task":
		return "pretool-agent"
	}
	return "pretool-file"
}

// runSimulate dry-runs the pretool hooks against a tool call: no log
// writes, no read-count state, and the policy comes from QM_POLICY.
func runSimulate(args []string, in io.Reader, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("simulate", pflag.ContinueOnError)
	fs.SetOutput(errw)
	tool := fs.StringP("tool", "t", "", "tool name (default: read a hook payload from stdin)")
	cmd := fs.StringP("cmd", "c", "", "Bash command")
	file := fs.StringP("file", "f", "", "file path")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm policy simulate - dry-run the hooks on a tool call")
		fmt.Fprintln(errw, "usage: qm policy simulate [-t TOOL] [-c CMD] [-f FILE]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	var inp hook.Input
	if *tool != "" {
		inp = hook.Input{ToolName: *tool, ToolInput: map[string]any{}}
		if *cmd != "" {
			inp.ToolInput["command"] = *cmd
		}
		if *file != "" {
			inp.ToolInput["file_path"] = *file
		}
	} else {
		var err error
		if inp, err = hook.ParseInput(in); err != nil {
			fmt.Fprintln(errw, "qm: parse payload:", err)
			return 2
		}
	}
	scratch, err := os.MkdirTemp("", "qm-simulate-")
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	defer os.RemoveAll(scratch)
	name := hookForTool(inp.ToolName)
	d, bypassed, _ := pretoolDecide(name, inp, filepath.Join(scratch, "reads"))
	switch {
	case d != nil && loadPolicy().Ladder.Shadow:
		fmt.Fprintf(out, "would_deny %s %s: %s\n", name, d.Rule, d.Reason)
	case d != nil:
		fmt.Fprintf(out, "deny %s %s: %s\n", name, d.Rule, d.Reason)
	case bypassed:
		fmt.Fprintf(out, "bypassed %s\n", name)
	default:
		fmt.Fprintf(out, "allow %s\n", name)
	}
	return 0
}
