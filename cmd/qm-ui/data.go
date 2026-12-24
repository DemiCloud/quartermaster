package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/target"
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
		name := "qm"
		if runtime.GOOS == "windows" {
			name = "qm.exe"
		}
		p := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "qm"
}

// hookArgs builds the `qm install|uninstall` arguments for a target; dry previews only.
func hookArgs(verb string, t target.Target, dry bool) []string {
	args := []string{verb, "--settings", filepath.Join(t.Claude, "settings.json"), "--state", t.State}
	if dry {
		args = append(args, "-n")
	}
	return args
}

// runQM runs bin with args and returns its trimmed combined output.
func runQM(bin string, args []string) (string, error) {
	out, err := exec.Command(bin, args...).CombinedOutput()
	res := strings.TrimSpace(string(out))
	if err != nil {
		if res == "" {
			res = err.Error()
		}
		return res, fmt.Errorf("%s", res)
	}
	return res, nil
}

// simulate runs qm for the current target: directly when local, through wsl.exe otherwise.
func (w *window) simulate(tool, arg string) (string, error) {
	if w.tgt.Kind == target.WSL {
		return simulate("wsl.exe", []string{"-d", w.tgt.Distro, "--", "qm"}, tool, arg)
	}
	return simulate(qmBinary(), nil, tool, arg)
}

// simulate runs the qm binary bin on a tool call and returns its one-line verdict.
func simulate(bin string, pre []string, tool, arg string) (string, error) {
	if strings.TrimSpace(tool) == "" {
		return "", fmt.Errorf("enter a tool name")
	}
	out, err := exec.Command(bin, append(pre, simArgs(tool, arg)...)...).CombinedOutput()
	res := strings.TrimSpace(string(out))
	if err != nil {
		if res == "" {
			res = err.Error()
		}
		return "", fmt.Errorf("%s", res)
	}
	return res, nil
}

// supRow is one supervisor label's run and outcome totals.
type supRow struct {
	Sup                                string
	Runs, Accepted, Reworked, Rejected int
}

// runInfo is what the log says about one delegation id.
type runInfo struct {
	class, sup, answered, outcome string
	answeredSet, seen             bool // seen: some non-outcome event carries this id
}

// runsOf folds events into per-id run facts, mirroring internal/stats: the
// last non-empty class and sup win, the answer is the last successful
// attempt, and the last outcome event decides the outcome.
func runsOf(ev []dlog.Event) map[string]*runInfo {
	m := map[string]*runInfo{}
	for _, e := range ev {
		if e.Hook != "" || e.ID == "" {
			continue
		}
		r := m[e.ID]
		if r == nil {
			r = &runInfo{}
			m[e.ID] = r
		}
		if e.Outcome != "" {
			r.outcome = e.Outcome
			continue
		}
		r.seen = true
		if e.Class != "" {
			r.class = e.Class
		}
		if e.Sup != "" {
			r.sup = e.Sup
		}
		if e.Skipped == "" && !e.Escalated && !e.Failed() {
			r.answered, r.answeredSet = e.Tier, true
		}
	}
	return m
}

// supRows totals runs by supervisor label, busiest first. Outcomes count only
// for answered runs; runs with no label show as "-".
func supRows(ev []dlog.Event) []supRow {
	m := map[string]*supRow{}
	for _, r := range runsOf(ev) {
		if !r.seen {
			continue // outcome-only id: no run behind it
		}
		label := r.sup
		if label == "" {
			label = "-"
		}
		s := m[label]
		if s == nil {
			s = &supRow{Sup: label}
			m[label] = s
		}
		s.Runs++
		if !r.answeredSet {
			continue
		}
		switch r.outcome {
		case dlog.Accepted:
			s.Accepted++
		case dlog.Reworked:
			s.Reworked++
		case dlog.Rejected:
			s.Rejected++
		}
	}
	out := make([]supRow, 0, len(m))
	for _, s := range m {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Runs != out[j].Runs {
			return out[i].Runs > out[j].Runs
		}
		return out[i].Sup < out[j].Sup
	})
	return out
}

// cells formats a sup row for the table.
func (r supRow) cells() [5]string {
	return [5]string{r.Sup, fmt.Sprint(r.Runs), fmt.Sprint(r.Accepted), fmt.Sprint(r.Reworked), fmt.Sprint(r.Rejected)}
}

// outcomeRow is the final outcome reported for one delegation id.
type outcomeRow struct {
	TS                                    int64
	ID, Tier, Class, Sup, Outcome, Method string
	Verified                              *bool
	CheckBy                               string
}

// outcomeRows returns one row per delegation id with an outcome, newest
// first. The last report wins; a later report without a check clears Verified.
func outcomeRows(ev []dlog.Event) []outcomeRow {
	runs := runsOf(ev)
	last := map[string]outcomeRow{}
	for _, e := range ev {
		if e.Hook != "" || e.Outcome == "" || e.ID == "" {
			continue
		}
		last[e.ID] = outcomeRow{TS: e.TS, ID: e.ID, Outcome: e.Outcome, Method: e.Method, Verified: e.Verified, CheckBy: e.CheckBy}
	}
	out := make([]outcomeRow, 0, len(last))
	for id, o := range last {
		if r := runs[id]; r != nil {
			o.Class, o.Sup = r.class, r.sup
			if r.answeredSet {
				o.Tier = r.answered
			}
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TS != out[j].TS {
			return out[i].TS > out[j].TS
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// dash shows an empty string as "-".
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// cells formats an outcome row for the table.
func (r outcomeRow) cells() [9]string {
	v := "-"
	if r.Verified != nil {
		v = "no"
		if *r.Verified {
			v = "yes"
		}
	}
	return [9]string{clock(r.TS), r.ID, dash(r.Tier), dash(r.Class), dash(r.Sup), r.Outcome, dash(r.Method), v, dash(r.CheckBy)}
}

// clock formats a Unix time for a table cell.
func clock(ts int64) string { return time.Unix(ts, 0).Format("01-02 15:04:05") }

// coverage reports how many delegation runs have an outcome, like the stats report.
func coverage(ev []dlog.Event) string {
	runs := 0
	rated := 0
	for _, r := range runsOf(ev) {
		if !r.seen {
			continue
		}
		runs++
		if r.outcome != "" {
			rated++
		}
	}
	return fmt.Sprintf("%d of %d delegations rated", rated, runs)
}

// reworkRow is one inferred same-path rework signal.
type reworkRow struct {
	TS            int64
	AgentID, Rule string
	Matched       bool
}

// reworkRows lists the inferred rework signals, newest first. Matched means
// the agent id belongs to a logged claude-sub delegation.
func reworkRows(ev []dlog.Event) []reworkRow {
	subs := map[string]bool{}
	for _, e := range ev {
		if e.Tier == "claude-sub" && e.AgentID != "" {
			subs[e.AgentID] = true
		}
	}
	var out []reworkRow
	for _, e := range ev {
		if e.Hook != "" && e.Verdict == dlog.Rework {
			out = append(out, reworkRow{TS: e.TS, AgentID: e.AgentID, Rule: e.Rule, Matched: e.AgentID != "" && subs[e.AgentID]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS > out[j].TS })
	return out
}

// cells formats a rework row for the table.
func (r reworkRow) cells() [4]string {
	m := "no"
	if r.Matched {
		m = "yes"
	}
	return [4]string{clock(r.TS), dash(r.AgentID), m, dash(r.Rule)}
}
