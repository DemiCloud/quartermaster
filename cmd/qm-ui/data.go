package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/inventory"
)

// itemRows returns the inventory rows of one kind as name, state, source, detail.
func itemRows(items []inventory.Item, kind string) [][4]string {
	var rows [][4]string
	for _, it := range items {
		if it.Kind != kind {
			continue
		}
		state := "on"
		if !it.Enabled {
			state = "off"
		}
		rows = append(rows, [4]string{it.Name, state, it.Source, it.Detail})
	}
	return rows
}

// tierRow is one tier's delegation totals.
type tierRow struct {
	Tier             string
	Calls, Failures  int
	Skips, Escalated int
	Tin, Tout        int64
}

// tierRows totals events by tier, busiest first.
func tierRows(ev []dlog.Event) []tierRow {
	m := map[string]*tierRow{}
	for _, e := range ev {
		if e.Hook != "" || e.Outcome != "" {
			continue // hook verdicts and outcomes are not delegation calls
		}
		r := m[e.Tier]
		if r == nil {
			r = &tierRow{Tier: e.Tier}
			m[e.Tier] = r
		}
		if e.Skipped != "" {
			r.Skips++
			continue
		}
		if e.Failed() {
			r.Failures++
		}
		r.Calls++
		if e.Escalated {
			r.Escalated++
		}
		r.Tin += e.Tin
		r.Tout += e.Tout
	}
	out := make([]tierRow, 0, len(m))
	for _, r := range m {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Tier < out[j].Tier
	})
	return out
}

// cells formats a tier row for the table.
func (r tierRow) cells() [6]string {
	return [6]string{r.Tier, fmt.Sprint(r.Calls), fmt.Sprint(r.Failures), fmt.Sprint(r.Skips), fmt.Sprint(r.Tin), fmt.Sprint(r.Tout)}
}

// simArgs builds the `qm policy simulate` arguments for a tool call: the
// argument is a command for Bash and a file path for every other tool.
func simArgs(tool, arg string) []string {
	tool, arg = strings.TrimSpace(tool), strings.TrimSpace(arg)
	args := []string{"policy", "simulate", "-t", tool}
	switch {
	case arg == "":
	case tool == "Bash":
		args = append(args, "-c", arg)
	default:
		args = append(args, "-f", arg)
	}
	return args
}

// qmBinary finds qm next to qm-ui, else on PATH.
func qmBinary() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "qm")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "qm"
}

// simulate runs the qm binary bin on a tool call and returns its one-line verdict.
func simulate(bin, tool, arg string) (string, error) {
	if strings.TrimSpace(tool) == "" {
		return "", fmt.Errorf("enter a tool name")
	}
	out, err := exec.Command(bin, simArgs(tool, arg)...).CombinedOutput()
	res := strings.TrimSpace(string(out))
	if err != nil {
		if res == "" {
			res = err.Error()
		}
		return "", fmt.Errorf("%s", res)
	}
	return res, nil
}
