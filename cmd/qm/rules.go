package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/demicloud/quartermaster/internal/rules"
)

const rulesUsage = `qm rules - per-language rules injected before edits
usage: qm rules list | add LANG GLOB... | edit LANG
`

func runRules(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, rulesUsage)
		return 2
	}
	dir := rules.Dir()
	cfg, err := rules.Load(dir)
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	switch args[0] {
	case "list":
		for _, l := range cfg.Names() {
			n := len(strings.Fields(rules.Text(dir, l)))
			fmt.Fprintf(out, "%-10s %4d words  %s\n", l, n, strings.Join(cfg.Languages[l], " "))
		}
		return 0
	case "add":
		if len(args) < 3 {
			fmt.Fprint(errw, rulesUsage)
			return 2
		}
		if cfg.Languages == nil {
			cfg.Languages = map[string][]string{}
		}
		cfg.Languages[args[1]] = append(cfg.Languages[args[1]], args[2:]...)
		if err := rules.Save(dir, cfg); err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		fmt.Fprintln(out, rules.FilePath(dir, args[1]))
		return 0
	case "edit":
		if len(args) != 2 || strings.ContainsAny(args[1], "/\\") {
			fmt.Fprint(errw, rulesUsage)
			return 2
		}
		p := rules.FilePath(dir, args[1])
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		ed := os.Getenv("EDITOR")
		if ed == "" {
			ed = "vi"
		}
		c := exec.Command(ed, p)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		return 0
	}
	fmt.Fprint(errw, rulesUsage)
	return 2
}
