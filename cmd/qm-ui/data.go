package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/install"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/target"
)

// kindItems returns the items of one kind, in scan order.
func kindItems(items []inventory.Item, kind string) []inventory.Item {
	var out []inventory.Item
	for _, it := range items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

// stateOf is the State cell of an item.
func stateOf(it inventory.Item) string {
	if it.Enabled {
		return "enabled"
	}
	return "disabled"
}

// itemRows returns the inventory rows of one kind as name, state, source, detail.
func itemRows(items []inventory.Item, kind string) [][4]string {
	var rows [][4]string
	for _, it := range kindItems(items, kind) {
		rows = append(rows, [4]string{it.Name, stateOf(it), it.Source, it.Detail})
	}
	return rows
}

// withDisabledHooks adds the hooks qm parked outside settings.json to items as
// disabled Hook items, keeping Scan's order. settingsPath is their source.
func withDisabledHooks(items []inventory.Item, parked []install.HookRef, settingsPath string) []inventory.Item {
	if len(parked) == 0 {
		return items
	}
	out := append([]inventory.Item(nil), items...)
	for _, h := range parked {
		out = append(out, inventory.Item{Kind: inventory.Hook, Name: h.Event, Enabled: false, Source: settingsPath,
			Detail: strings.TrimSpace(h.Matcher + " " + h.Command), Path: settingsPath})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Detail < out[j].Detail
	})
	return out
}

// canToggle reports whether an item of this kind has an enable/disable action.
func canToggle(kind string) bool {
	switch kind {
	case inventory.Plugin, inventory.Skill, inventory.Agent, inventory.MCP, inventory.Hook:
		return true
	}
	return false
}

// toggleLabel is the menu label for flipping an item: Disable when enabled.
func toggleLabel(it inventory.Item) string {
	if it.Enabled {
		return "&Disable"
	}
	return "&Enable"
}

// fileBacked reports whether Enter on the item shows a file's contents.
func fileBacked(it inventory.Item) bool {
	switch it.Kind {
	case inventory.File, inventory.Skill, inventory.Agent:
		return it.Path != ""
	}
	return false
}

// detailText is what Enter shows for an item that has no file of its own.
func detailText(it inventory.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Name:   %s\nKind:   %s\nState:  %s\nSource: %s\n", it.Name, it.Kind, stateOf(it), it.Source)
	if it.Detail != "" {
		fmt.Fprintf(&b, "Detail: %s\n", it.Detail)
	}
	if it.Path != "" {
		fmt.Fprintf(&b, "File:   %s\n", it.Path)
	}
	return b.String()
}

// resolveHook finds the matcher and command of a Hook item, which Scan folds
// into one Detail string: in the parked list when disabled, else in settings.json.
func resolveHook(settingsPath, stateDir string, it inventory.Item) (matcher, command string, err error) {
	if !it.Enabled {
		parked, err := install.DisabledHooks(stateDir)
		if err != nil {
			return "", "", err
		}
		for _, h := range parked {
			if h.Event == it.Name && strings.TrimSpace(h.Matcher+" "+h.Command) == it.Detail {
				return h.Matcher, h.Command, nil
			}
		}
		return "", "", fmt.Errorf("hook %s %q is not in the disabled list", it.Name, it.Detail)
	}
	b, err := os.ReadFile(settingsPath)
	if err != nil {
		return "", "", err
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return "", "", err
	}
	for _, g := range s.Hooks[it.Name] {
		for _, h := range g.Hooks {
			if strings.TrimSpace(g.Matcher+" "+h.Command) == it.Detail {
				return g.Matcher, h.Command, nil
			}
		}
	}
	return "", "", fmt.Errorf("hook %s %q is not in %s", it.Name, it.Detail, settingsPath)
}

// setEnabled applies an enable/disable to one item in the target's settings.
func setEnabled(t target.Target, it inventory.Item, on bool, now time.Time) error {
	sp := filepath.Join(t.Claude, "settings.json")
	switch it.Kind {
	case inventory.Plugin:
		return install.SetPlugin(sp, t.State, it.Name, on, now)
	case inventory.Skill:
		return install.SetSkill(sp, t.State, it.Name, on, now)
	case inventory.Agent:
		return install.SetAgent(sp, t.State, it.Name, on, now)
	case inventory.MCP:
		return install.SetMCP(sp, t.State, it.Name, on, now)
	case inventory.Hook:
		m, c, err := resolveHook(sp, t.State, it)
		if err != nil {
			return err
		}
		if on {
			return install.EnableHook(sp, t.State, it.Name, m, c, now)
		}
		return install.DisableHook(sp, t.State, it.Name, m, c, now)
	}
	return fmt.Errorf("%s cannot be switched", it.Kind)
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
// A WSL target's paths are given as the distro sees them.
func hookArgs(verb string, t target.Target, dry bool) []string {
	at := func(p string) string {
		if _, linux, ok := splitUNC(p); ok {
			return linux
		}
		return p
	}
	sp := at(filepath.Join(t.Claude, "settings.json"))
	args := []string{verb, "--settings", sp, "--state", at(t.State)}
	if dry {
		args = append(args, "-n")
	}
	return args
}

// hookCommand is the program and arguments that run qm install|uninstall for a
// target. Hooks name the qm that wrote them, so a WSL target uses its own.
func hookCommand(verb string, t target.Target, dry bool) (string, []string) {
	if t.Kind == target.WSL {
		return "wsl.exe", append(wslQM(t.Distro), hookArgs(verb, t, dry)...)
	}
	return qmBinary(), hookArgs(verb, t, dry)
}

// runQM runs bin with args and returns its trimmed combined output.
func runQM(bin string, args []string) (string, error) {
	out, err := command(bin, args...).CombinedOutput()
	res := strings.TrimSpace(string(out))
	if err != nil {
		if res == "" {
			res = err.Error()
		}
		return res, fmt.Errorf("%s", res)
	}
	return res, nil
}

// wslScript finds qm where it is usually installed: wsl.exe starts no login
// shell, and PATH is often extended only for interactive ones.
const wslScript = `PATH="$PATH:$HOME/.local/bin:$HOME/go/bin"; exec qm "$@"`

// wslQM is the wsl.exe arguments that come before qm's own. --exec keeps a
// shell from reading them a second time.
func wslQM(distro string) []string {
	return []string{"-d", distro, "--exec", "sh", "-c", wslScript, "qm"}
}

// simulate runs qm for the current target: directly when local, through wsl.exe otherwise.
func (w *window) simulate(tool, arg string) (string, error) {
	if w.tgt.Kind == target.WSL {
		return simulate("wsl.exe", wslQM(w.tgt.Distro), tool, arg)
	}
	return simulate(qmBinary(), nil, tool, arg)
}

// simulate runs the qm binary bin on a tool call and returns its one-line verdict.
func simulate(bin string, pre []string, tool, arg string) (string, error) {
	if strings.TrimSpace(tool) == "" {
		return "", fmt.Errorf("enter a tool name")
	}
	out, err := command(bin, append(pre, simArgs(tool, arg)...)...).CombinedOutput()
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
	Sup                                          string
	Runs, Answered, Accepted, Reworked, Rejected int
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
		s.Answered++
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
