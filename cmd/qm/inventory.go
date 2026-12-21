package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/inventory"
)

func claudeDir() string {
	if p := os.Getenv("QM_CLAUDE_DIR"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func runInventory(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("inventory", pflag.ContinueOnError)
	fs.SetOutput(errw)
	fs.Usage = func() { fmt.Fprintln(errw, "usage: qm inventory [--json]") }
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	items, err := inventory.Scan(claudeDir())
	if err != nil {
		fmt.Fprintf(errw, "qm: %v\n", err)
		return 1
	}
	if *asJSON {
		if items == nil {
			items = []inventory.Item{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(items)
		return 0
	}
	for _, it := range items {
		mark := "[x]"
		if !it.Enabled {
			mark = "[ ]"
		}
		line := fmt.Sprintf("%s %-6s %s", mark, it.Kind, it.Name)
		if it.Detail != "" {
			line += "  " + it.Detail
		}
		fmt.Fprintln(out, line)
	}
	return 0
}
