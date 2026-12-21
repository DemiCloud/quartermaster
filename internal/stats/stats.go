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
	Order  []string
	Claude []string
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
	skipped     int
	escalated   int
	skipReasons map[string]int
}

// Render writes the statistics report for ev to w. When byProject is true a
// per-project (CWD) call table is included.
func Render(w io.Writer, ev []dlog.Event, byProject bool, opt Options) {
	tiers := make(map[string]*tierStat)
	get := func(name string) *tierStat {
		ts := tiers[name]
		if ts == nil {
			ts = &tierStat{skipReasons: make(map[string]int)}
			tiers[name] = ts
		}
		return ts
	}

	proj := make(map[string]map[string]int)

	for _, e := range ev {
		if e.Skipped != "" {
			ts := get("free-ask")
			ts.skipped++
			ts.skipReasons["skip:"+e.Skipped]++
			continue
		}
		if e.Escalated {
			get(e.Tier).escalated++
			continue
		}
		ts := get(e.Tier)
		ts.calls++
		if e.Failed() {
			ts.fail++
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
		if ts.calls > 0 && !listed[name] && name != "free-ask" {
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

	if fa := tiers["free-ask"]; fa != nil && (fa.skipped > 0 || fa.escalated > 0) {
		b.WriteString("\n")
		fmt.Fprintf(&b, "free-ask: %d cooldown skips, %d full escalations to Haiku\n", fa.skipped, fa.escalated)
	}

	b.WriteString("\n")
	off, claude := int64(0), int64(0)
	for name, ts := range tiers {
		switch {
		case name == "free-ask":
		case opt.isClaude(name):
			claude += ts.tin + ts.tout
		default:
			off += ts.tin + ts.tout
		}
	}
	fmt.Fprintf(&b, "processed off-Claude: %s tokens\n", thousands(off))

	fmt.Fprintf(&b, "Claude subagents:     %s tokens\n", thousands(claude))

	b.WriteString("note: 'processed' = work a Claude tier would otherwise have read/written; it is an upper bound on savings,\n")
	b.WriteString("since Claude still reads each result. Main-session tokens are not logged here.\n")

	io.WriteString(w, b.String())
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
