// Package stats renders delegation-log statistics reports.
package stats

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/demicloud/quartermaster/internal/dlog"
)

// ClaudeSub is the tier the hooks record Claude subagent spawns under.
const ClaudeSub = "claude-sub"

// Options names the user's tiers. Order is the configured tier priority
// (columns and "unused" lines); Claude lists tiers that count as Claude
// spend. ClaudeSub always counts. Tiers seen in the log but absent from Order
// are appended alphabetically, so nothing is hidden.
type Options struct {
	Order    []string
	Claude   []string
	Prices   map[string]Price // USD per million tokens, by tier; absent means unpriced
	Baseline string           // tier whose price the offloaded work would otherwise have cost
	Usage    []ModelUse       // Claude token usage from session transcripts; nil omits the section
}

// ModelUse is one model's Claude usage, main session or subagents.
type ModelUse struct {
	Model                          string
	Sub                            bool
	Msgs                           int64
	In, CacheWrite, CacheRead, Out int64
}

// Price is a tier's USD price per million tokens.
type Price struct{ In, Out float64 }

func (p Price) cost(tin, tout int64) float64 {
	return (float64(tin)*p.In + float64(tout)*p.Out) / 1e6
}

func (o Options) isClaude(tier string) bool {
	if tier == ClaudeSub {
		return true
	}
	for _, c := range o.Claude {
		if c == tier {
			return true
		}
	}
	return false
}

type tierStat struct {
	calls       int
	fail        int
	tin         int64
	tout        int64
	secs        float64
	okSecs      []float64 // latency of successful calls
	cost        float64
	skipped     int
	escalated   int
	skipReasons map[string]int
	outcomes    map[string]int // accepted, reworked, rejected, by final report
}

// Render writes the statistics report for ev to w. When byProject is true a
// per-project (CWD) call table is included.
func Render(w io.Writer, ev []dlog.Event, byProject bool, opt Options) {
	tiers := make(map[string]*tierStat)
	get := func(name string) *tierStat {
		ts := tiers[name]
		if ts == nil {
			ts = &tierStat{skipReasons: make(map[string]int), outcomes: make(map[string]int)}
			tiers[name] = ts
		}
		return ts
	}

	proj := make(map[string]map[string]int)

	// A delegation's answer is its one successful event; the last outcome
	// reported for its id is the one that counts.
	answered := make(map[string]string) // id -> tier that answered
	final := make(map[string]string)    // id -> outcome
	checked := make(map[string]bool)    // id -> qm-run check passed, from the last outcome
	runs, escRuns := make(map[string]bool), make(map[string]bool)
	classOf := make(map[string]string) // id -> caller-declared task class
	supOf := make(map[string]string)   // id -> caller-declared supervisor model
	type hookStat struct{ deny, would, bypass, errs int }
	hooks := make(map[string]*hookStat)
	rules := make(map[string]int)     // deny and would_deny by rule
	denied := make(map[string]int)    // auto mode denials by reason label; not a qm verdict
	reworkSignals := 0                // inferred same-path rework; kept out of the hook table
	reworkAgents := map[string]bool{} // distinct subagent ids behind those signals
	subRuns := map[string]bool{}      // agent ids of logged claude-sub runs
	for _, e := range ev {
		if e.Tier == "claude-sub" && e.AgentID != "" {
			subRuns[e.AgentID] = true
		}
		if e.Hook != "" && e.Verdict == dlog.Rework {
			reworkSignals++
			if e.AgentID != "" {
				reworkAgents[e.AgentID] = true
			}
			continue
		}
		if e.Hook != "" && e.Verdict == dlog.AutoDenied {
			denied[e.Rule]++
			continue
		}
		if e.Hook != "" {
			h := hooks[e.Hook]
			if h == nil {
				h = &hookStat{}
				hooks[e.Hook] = h
			}
			switch e.Verdict {
			case dlog.Deny:
				h.deny++
				rules[e.Rule]++
			case dlog.Would:
				h.would++
				rules[e.Rule]++
			case dlog.Bypass:
				h.bypass++
			case dlog.Error:
				h.errs++
			}
			continue
		}
		switch {
		case e.Outcome != "":
			final[e.ID] = e.Outcome
			if e.Verified != nil {
				checked[e.ID] = *e.Verified
			} else {
				delete(checked, e.ID) // the last report carries no check
			}
			continue
		case e.ID != "":
			runs[e.ID] = true
			if e.Class != "" {
				classOf[e.ID] = e.Class
			}
			if e.Sup != "" {
				supOf[e.ID] = e.Sup
			}
			if e.Escalated {
				escRuns[e.ID] = true
			}
		}
		if e.ID != "" && e.Skipped == "" && !e.Escalated && !e.Failed() {
			answered[e.ID] = e.Tier
		}
	}
	for id, out := range final {
		if tier, ok := answered[id]; ok {
			get(tier).outcomes[out]++
		}
	}
	net := int64(0)
	saved := 0.0
	base, hasBase := opt.Prices[opt.Baseline]

	for _, e := range ev {
		if e.Outcome != "" || e.Hook != "" {
			continue
		}
		if e.Skipped != "" {
			ts := get(e.Tier)
			ts.skipped++
			ts.skipReasons[e.Skipped]++
			continue
		}
		if e.Escalated {
			get(e.Tier).escalated++
			continue
		}
		price := opt.Prices[e.Tier]
		// A call with no output (an embedding, a kernel launch) is not work
		// Claude would have read back, so it is not offload and saves nothing.
		if !e.Failed() && e.Tout > 0 && !opt.isClaude(e.Tier) && final[e.ID] != dlog.Rejected {
			net += e.Tin - e.Tout
			if hasBase {
				saved += base.cost(e.Tin, e.Tout) - price.cost(e.Tin, e.Tout)
			}
		}
		ts := get(e.Tier)
		ts.calls++
		ts.cost += price.cost(e.Tin, e.Tout)
		if e.Failed() {
			ts.fail++
		} else if e.Secs > 0 {
			ts.okSecs = append(ts.okSecs, e.Secs)
		}
		ts.tin += e.Tin
		ts.tout += e.Tout
		ts.secs += e.Secs
		if byProject {
			name := e.CWD
			if name == "" {
				name = "?"
			}
			m := proj[name]
			if m == nil {
				m = make(map[string]int)
				proj[name] = m
			}
			m[e.Tier]++
		}
	}

	// columns: configured tiers first, then any other tier with calls.
	columns := append([]string(nil), opt.Order...)
	listed := make(map[string]bool, len(columns))
	for _, c := range columns {
		listed[c] = true
	}
	var extra []string
	for name, ts := range tiers {
		if ts.calls > 0 && !listed[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	columns = append(columns, extra...)

	var b strings.Builder

	fmt.Fprintf(&b, "%-12s%7s%6s%10s%10s\n", "tier", "calls", "fail", "tok in", "tok out")

	names := make([]string, 0, len(tiers))
	for name, ts := range tiers {
		if ts.calls > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		ts := tiers[name]
		fmt.Fprintf(&b, "%-12s%7d%6d%10d%10d\n", name, ts.calls, ts.fail, ts.tin, ts.tout)
	}

	for _, name := range opt.Order {
		ts := tiers[name]
		if ts == nil || ts.calls == 0 {
			fmt.Fprintf(&b, "%-12s%7d   (unused in this window)\n", name, 0)
		}
	}

	if len(names) > 0 {
		b.WriteString("\n")
		fmt.Fprintf(&b, "%-12s%9s%9s%9s%8s%7s%6s%6s%6s\n", "per call", "avg in", "avg out", "avg s", "p95 s", "fail%", "acc", "rew", "rej")
		for _, name := range names {
			ts := tiers[name]
			ok := int64(ts.calls - ts.fail)
			avg := func(n int64) string {
				if ok == 0 {
					return "-"
				}
				return strconv.FormatInt(n/ok, 10)
			}
			secs := "-"
			if ok > 0 {
				secs = fmt.Sprintf("%.1f", ts.secs/float64(ok))
			}
			fmt.Fprintf(&b, "%-12s%9s%9s%9s%8s%7d%6d%6d%6d\n", name, avg(ts.tin), avg(ts.tout), secs, p95(ts.okSecs),
				ts.fail*100/ts.calls, ts.outcomes[dlog.Accepted], ts.outcomes[dlog.Reworked], ts.outcomes[dlog.Rejected])
		}
	}

	if byProject {
		b.WriteString("\n")
		fmt.Fprintf(&b, "%-16s", "project")
		for _, tier := range columns {
			fmt.Fprintf(&b, "%11s", tier)
		}
		b.WriteString("\n")

		type row struct {
			name  string
			total int
		}
		rows := make([]row, 0, len(proj))
		for name, m := range proj {
			total := 0
			for _, c := range m {
				total += c
			}
			rows = append(rows, row{name: name, total: total})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].total != rows[j].total {
				return rows[i].total > rows[j].total
			}
			return rows[i].name < rows[j].name
		})
		for _, r := range rows {
			fmt.Fprintf(&b, "%-16s", r.name)
			for _, tier := range columns {
				fmt.Fprintf(&b, "%11d", proj[r.name][tier])
			}
			b.WriteString("\n")
		}
	}

	var flow []string
	for _, name := range sortedKeys(tiers) {
		ts := tiers[name]
		if ts.skipped == 0 && ts.escalated == 0 {
			continue
		}
		var parts []string
		if ts.skipped > 0 {
			rs := make([]string, 0, len(ts.skipReasons))
			for _, r := range sortedKeys(ts.skipReasons) {
				rs = append(rs, fmt.Sprintf("%s %d", r, ts.skipReasons[r]))
			}
			parts = append(parts, fmt.Sprintf("%d skipped (%s)", ts.skipped, strings.Join(rs, ", ")))
		}
		if ts.escalated > 0 {
			parts = append(parts, fmt.Sprintf("%d escalated", ts.escalated))
		}
		flow = append(flow, fmt.Sprintf("%s: %s", name, strings.Join(parts, ", ")))
	}
	if len(flow) > 0 || len(runs) > 0 {
		b.WriteString("\n")
		for _, l := range flow {
			b.WriteString(l + "\n")
		}
		if len(runs) > 0 {
			fmt.Fprintf(&b, "delegations: %d, %d fell through the whole ladder (%d%%)\n", len(runs), len(escRuns), len(escRuns)*100/len(runs))
			rated := 0
			for id := range final {
				if runs[id] {
					rated++
				}
			}
			fmt.Fprintf(&b, "outcomes: %d of %d delegations rated (%d%%)\n", rated, len(runs), rated*100/len(runs))
			pass, fail := 0, 0
			for id, ok := range checked {
				if !runs[id] {
					continue
				}
				if ok {
					pass++
				} else {
					fail++
				}
			}
			if pass+fail > 0 {
				fmt.Fprintf(&b, "verified: %d of %d rated checked by qm (%d passed, %d failed)\n", pass+fail, rated, pass, fail)
			}
			for _, br := range []struct {
				name string
				of   map[string]string
			}{{"class", classOf}, {"sup", supOf}} {
				if len(br.of) == 0 {
					continue
				}
				type labelStat struct{ runs, acc, rew, rej int }
				labels := make(map[string]*labelStat)
				for id := range runs {
					c := br.of[id]
					if c == "" {
						c = "-"
					}
					cs := labels[c]
					if cs == nil {
						cs = &labelStat{}
						labels[c] = cs
					}
					cs.runs++
					switch final[id] {
					case dlog.Accepted:
						cs.acc++
					case dlog.Reworked:
						cs.rew++
					case dlog.Rejected:
						cs.rej++
					}
				}
				fmt.Fprintf(&b, "%-14s%6s%6s%6s%6s\n", br.name, "runs", "acc", "rew", "rej")
				for _, c := range sortedKeys(labels) {
					cs := labels[c]
					fmt.Fprintf(&b, "%-14s%6d%6d%6d%6d\n", c, cs.runs, cs.acc, cs.rew, cs.rej)
				}
			}
		}
	}

	if len(hooks) > 0 {
		b.WriteString("\n")
		fmt.Fprintf(&b, "%-14s%8s%7s%9s%8s\n", "hook", "denied", "would", "bypassed", "errors")
		for _, name := range sortedKeys(hooks) {
			h := hooks[name]
			fmt.Fprintf(&b, "%-14s%8d%7d%9d%8d\n", name, h.deny, h.would, h.bypass, h.errs)
		}
		var rs []string
		for _, r := range sortedKeys(rules) {
			if r != "" {
				rs = append(rs, fmt.Sprintf("%s %d", r, rules[r]))
			}
		}
		if len(rs) > 0 {
			fmt.Fprintf(&b, "rules: %s\n", strings.Join(rs, ", "))
		}
	}

	if reworkSignals > 0 {
		matched := 0
		for id := range reworkAgents {
			if subRuns[id] {
				matched++
			}
		}
		fmt.Fprintf(&b, "\ninferred (weak): %d same-path rework signals (main re-edited a subagent's file within 10m); %d subagent runs, %d matched to logged runs\n", reworkSignals, len(reworkAgents), matched)
	}

	if len(denied) > 0 {
		parts := make([]string, 0, len(denied))
		for _, r := range sortedKeys(denied) {
			parts = append(parts, fmt.Sprintf("%s %d", r, denied[r]))
		}
		fmt.Fprintf(&b, "\nauto mode denials: %s\n", strings.Join(parts, ", "))
	}

	if len(opt.Prices) > 0 {
		b.WriteString("\n")
		fmt.Fprintf(&b, "%-12s%10s\n", "cost", "USD")
		total := 0.0
		for _, name := range names {
			if _, ok := opt.Prices[name]; ok {
				fmt.Fprintf(&b, "%-12s%10.4f\n", name, tiers[name].cost)
				total += tiers[name].cost
			}
		}
		fmt.Fprintf(&b, "%-12s%10.4f\n", "total", total)
		if hasBase {
			fmt.Fprintf(&b, "saved vs %s: $%.4f\n", opt.Baseline, saved)
		}
	}

	b.WriteString("\n")
	off, claude := int64(0), int64(0)
	for name, ts := range tiers {
		switch {
		case opt.isClaude(name):
			claude += ts.tin + ts.tout
		default:
			off += ts.tin + ts.tout
		}
	}
	fmt.Fprintf(&b, "processed off-Claude: %s tokens\n", thousands(off))
	fmt.Fprintf(&b, "net offload:          %s tokens\n", thousands(net))

	fmt.Fprintf(&b, "Claude subagents:     %s tokens\n", thousands(claude))

	b.WriteString("note: 'processed' counts every token an off-Claude tier read and wrote; 'net offload' is read minus the result tokens\n")
	b.WriteString("Claude reads back, over answered calls not reported rejected.\n")
	renderUsage(&b, opt.Usage, net)

	io.WriteString(w, b.String())
}

// renderUsage writes the Claude usage table and the share of work done off
// Claude. Quota weighting is not published, so it shows raw token counts and
// one ratio over fresh tokens (uncached input, cache writes, output); cache
// reads are listed but left out of the ratio.
func renderUsage(b *strings.Builder, use []ModelUse, net int64) {
	if len(use) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%-24s%7s%12s%12s%14s%11s\n", "claude usage", "msgs", "in", "cache wr", "cache rd", "out")
	var fresh int64
	for _, u := range use {
		who := "main"
		if u.Sub {
			who = "sub"
		}
		name := strings.TrimPrefix(u.Model, "claude-")
		fmt.Fprintf(b, "%-5s%-19s%7s%12s%12s%14s%11s\n", who, name, thousands(u.Msgs),
			thousands(u.In), thousands(u.CacheWrite), thousands(u.CacheRead), thousands(u.Out))
		fresh += u.In + u.CacheWrite + u.Out
	}
	if net > 0 || fresh > 0 {
		fmt.Fprintf(b, "off-Claude share of fresh tokens: %.1f%% (%s net offload vs %s Claude in+cache wr+out)\n",
			100*float64(net)/float64(net+fresh), thousands(net), thousands(fresh))
	}
	b.WriteString("note: from session transcripts; subagent usage here overlaps the Claude subagents line above\n")
}

// p95 returns the 95th percentile of v (nearest rank) in seconds,
// or "-" when v is empty.
func p95(v []float64) string {
	if len(v) == 0 {
		return "-"
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return fmt.Sprintf("%.1f", s[(len(s)*95+99)/100-1])
}

// thousands formats n with thousands separators (1,234,567).
func thousands(n int64) string {
	if n < 0 {
		return "-" + thousands(-n)
	}
	s := strconv.FormatInt(n, 10)
	var out []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, byte(c))
	}
	return string(out)
}

// sortedKeys returns m's keys in alphabetical order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
