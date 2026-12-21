package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/lintctx"
)

func runLint(args []string, out, errw io.Writer) int {
	if len(args) > 0 && args[0] == "context" {
		return runLintContext(args[1:], out, errw)
	}
	fmt.Fprintln(errw, "usage: qm lint context [flags] [file...]")
	return 2
}

func runLintContext(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("lint context", pflag.ContinueOnError)
	fs.SetOutput(errw)
	fs.Usage = func() {
		fmt.Fprintln(errw, "usage: qm lint context [flags] [file...]")
		fs.PrintDefaults()
	}
	maxLines := fs.Int("max-lines", 150, "line budget per file (0 = off)")
	maxBytes := fs.Int("max-bytes", 6144, "byte budget per file (0 = off)")
	dups := fs.Int("dups", 0, "report lines shared by at least N files (0 = off)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	paths := fs.Args()
	if len(paths) == 0 {
		paths = defaultContextFiles()
	}
	if len(paths) == 0 {
		fmt.Fprintln(errw, "qm: no context files found")
		return 1
	}

	lim := lintctx.Limits{MaxLines: *maxLines, MaxBytes: *maxBytes}
	rc := 0
	for _, p := range paths {
		res, err := lintctx.Check(p, lim)
		if err != nil {
			fmt.Fprintf(errw, "qm: %v\n", err)
			rc = 1
			continue
		}
		status := "ok"
		if len(res.Reasons) > 0 {
			status = "OVER " + strings.Join(res.Reasons, ", ")
			rc = 1
		}
		fmt.Fprintf(out, "%-40s %5d lines %6d words %7d bytes  %s\n",
			p, res.Lines, res.Words, res.Bytes, status)
	}

	if *dups > 0 {
		ds, err := lintctx.Dups(paths, *dups)
		if err != nil {
			fmt.Fprintf(errw, "qm: %v\n", err)
			return 1
		}
		for _, d := range ds {
			fmt.Fprintf(out, "dup x%d: %s\n", len(d.Files), d.Line)
		}
	}
	return rc
}

// defaultContextFiles returns the global CLAUDE.md plus AGENTS.md and
// CLAUDE.md in the current directory, keeping only those that exist.
func defaultContextFiles() []string {
	cands := []string{
		filepath.Join(claudeDir(), "CLAUDE.md"),
		"AGENTS.md",
		"CLAUDE.md",
	}
	var found []string
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			found = append(found, c)
		}
	}
	return found
}
