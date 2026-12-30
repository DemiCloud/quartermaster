package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/install"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/target"
)

func TestItemRows(t *testing.T) {
	items := []inventory.Item{
		{Kind: inventory.Plugin, Name: "alice@example.org", Enabled: true, Source: "settings.json"},
		{Kind: inventory.Plugin, Name: "bob@example.org", Enabled: false, Source: "settings.json"},
		{Kind: inventory.Skill, Name: "pickup", Enabled: true, Source: "skills/pickup"},
	}
	tests := []struct {
		kind string
		want [][4]string
	}{
		{inventory.Plugin, [][4]string{{"alice@example.org", "enabled", "settings.json", ""}, {"bob@example.org", "disabled", "settings.json", ""}}},
		{inventory.Skill, [][4]string{{"pickup", "enabled", "skills/pickup", ""}}},
		{inventory.MCP, nil},
	}
	for _, tc := range tests {
		if got := itemRows(items, tc.kind); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.kind, got, tc.want)
		}
	}
}

func TestTierRows(t *testing.T) {
	no := false
	ev := []dlog.Event{
		{Tier: "local", Tin: 10, Tout: 2},
		{Tier: "local", OK: &no},
		{Tier: "free", Skipped: "cooldown"},
		{Tier: "free", Tin: 5, Tout: 1, Escalated: true},
		{Tier: "haiku", Tin: 1},
		{Tier: "haiku", Tin: 1},
		{Tier: "haiku", Tin: 1},
		{Hook: "pretool-bash", Verdict: "deny"},
		{ID: "abc", Outcome: "accepted"},
	}
	got := tierRows(ev)
	want := []tierRow{
		{Tier: "haiku", Calls: 3, Tin: 3},
		{Tier: "local", Calls: 2, Failures: 1, Tin: 10, Tout: 2},
		{Tier: "free", Calls: 1, Skips: 1, Escalated: 1, Tin: 5, Tout: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSimArgs(t *testing.T) {
	tests := []struct {
		tool, arg string
		want      []string
	}{
		{"Bash", "ls -la", []string{"policy", "simulate", "-t", "Bash", "-c", "ls -la"}},
		{" Read ", " /etc/hosts ", []string{"policy", "simulate", "-t", "Read", "-f", "/etc/hosts"}},
		{"Agent", "", []string{"policy", "simulate", "-t", "Agent"}},
	}
	for _, tc := range tests {
		if got := simArgs(tc.tool, tc.arg); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q %q: got %v, want %v", tc.tool, tc.arg, got, tc.want)
		}
	}
}

func TestSimulate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	// /bin/echo stands in for qm: it prints the arguments it is given.
	got, err := simulate("/bin/echo", nil, "Bash", "ls")
	if err != nil || !strings.Contains(got, "simulate -t Bash -c ls") {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := simulate("/bin/echo", nil, " ", "x"); err == nil {
		t.Error("empty tool: want error")
	}
	if _, err := simulate("/nonexistent/qm", nil, "Bash", "ls"); err == nil {
		t.Error("missing binary: want error")
	}
}

func testRunLog() []dlog.Event {
	yes, no := true, false
	return []dlog.Event{
		{TS: 1, Tier: "local", ID: "a", Sup: "opus", Class: "read", Escalated: true},
		{TS: 2, Tier: "groq", ID: "a", Sup: "opus", Class: "read"},
		{TS: 3, Tier: "local", ID: "b", Sup: "opus"},
		{TS: 4, Tier: "local", ID: "c"},
		{TS: 5, Tier: "claude-sub", ID: "d", AgentID: "ag1"},
		{TS: 6, ID: "a", Outcome: dlog.Reworked, Method: dlog.MethodExplicit, Verified: &no, CheckBy: dlog.CheckSupervisor},
		{TS: 7, ID: "a", Outcome: dlog.Accepted, Method: dlog.MethodExplicit, Verified: &yes, CheckBy: dlog.CheckWorker},
		{TS: 8, ID: "b", Outcome: dlog.Rejected, Method: dlog.MethodExplicit},
		{TS: 9, ID: "b", Outcome: dlog.Rejected, Method: dlog.MethodExplicit},
		{TS: 10, ID: "c", Outcome: dlog.Accepted, Verified: &yes},
		{TS: 11, ID: "c", Outcome: dlog.Accepted}, // no check: clears Verified
		{TS: 12, Hook: "rework", Verdict: dlog.Rework, Rule: "same-path", AgentID: "ag1"},
		{TS: 13, Hook: "rework", Verdict: dlog.Rework, Rule: "same-path", AgentID: "ag9"},
		{TS: 14, Hook: "pretool-bash", Verdict: dlog.Deny, Rule: "x"},
	}
}

func TestSupRows(t *testing.T) {
	got := supRows(testRunLog())
	want := []supRow{
		{Sup: "-", Runs: 2, Answered: 2, Accepted: 1},
		{Sup: "opus", Runs: 2, Answered: 2, Accepted: 1, Rejected: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// A run that no endpoint answered returned nothing to evaluate.
	failed := supRows([]dlog.Event{{TS: 1, Tier: "local", ID: "e", Sup: "opus", Escalated: true}})
	if len(failed) != 1 || failed[0].Runs != 1 || failed[0].Answered != 0 {
		t.Errorf("unanswered run: got %+v", failed)
	}
	if got := supRows(nil); len(got) != 0 {
		t.Errorf("empty log: got %v", got)
	}
}

func TestOutcomeRows(t *testing.T) {
	yes := true
	got := outcomeRows(testRunLog())
	want := []outcomeRow{
		{TS: 11, ID: "c", Tier: "local", Outcome: dlog.Accepted},
		{TS: 9, ID: "b", Tier: "local", Sup: "opus", Outcome: dlog.Rejected, Method: dlog.MethodExplicit},
		{TS: 7, ID: "a", Tier: "groq", Class: "read", Sup: "opus", Outcome: dlog.Accepted, Method: dlog.MethodExplicit, Verified: &yes, CheckBy: dlog.CheckWorker},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	cells := got[2].cells()
	if cells[2] != "groq" || cells[7] != "yes" || cells[8] != "worker" {
		t.Errorf("cells: %v", cells)
	}
	if v := got[0].cells()[7]; v != "-" {
		t.Errorf("unverified cell: %q", v)
	}
}

func TestCoverage(t *testing.T) {
	tests := []struct {
		name string
		ev   []dlog.Event
		want string
	}{
		{"empty", nil, "0 of 0 delegations rated"},
		{"mixed", testRunLog(), "3 of 4 delegations rated"},
		{"skipped-only run counts", []dlog.Event{{TS: 1, Tier: "local", ID: "x", Skipped: "no backend"}}, "0 of 1 delegations rated"},
	}
	for _, tc := range tests {
		if got := coverage(tc.ev); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestReworkRows(t *testing.T) {
	got := reworkRows(testRunLog())
	want := []reworkRow{
		{TS: 13, AgentID: "ag9", Rule: "same-path"},
		{TS: 12, AgentID: "ag1", Rule: "same-path", Matched: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if c := got[1].cells(); c[2] != "yes" || c[3] != "same-path" {
		t.Errorf("cells: %v", c)
	}
}

func TestSimulatePrefix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	// The wsl.exe prefix comes before the qm arguments.
	got, err := simulate("/bin/echo", wslQM("Ubuntu"), "Read", "/etc/hosts")
	if err != nil || !strings.Contains(got, "exec qm \"$@\" qm policy simulate -t Read -f /etc/hosts") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestDue(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name   string
		kind   target.Kind
		loaded time.Time
		want   bool
	}{
		{"local always", target.Local, now, true},
		{"wsl fresh", target.WSL, now.Add(-5 * time.Second), false},
		{"wsl stale", target.WSL, now.Add(-40 * time.Second), true},
	} {
		w := &window{tgt: target.Target{Kind: tc.kind}, loaded: tc.loaded}
		if got := w.due(now); got != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHookArgs(t *testing.T) {
	tg := target.Target{Claude: filepath.Join("c", ".claude"), State: "st"}
	want := []string{"install", "--settings", filepath.Join("c", ".claude", "settings.json"), "--state", "st", "-n"}
	if got := hookArgs("install", tg, true); !reflect.DeepEqual(got, want) {
		t.Errorf("dry: got %v, want %v", got, want)
	}
	if got := hookArgs("uninstall", tg, false); len(got) != 5 || got[0] != "uninstall" {
		t.Errorf("live: got %v", got)
	}
}

func TestWithDisabledHooks(t *testing.T) {
	items := []inventory.Item{
		{Kind: inventory.Hook, Name: "PreToolUse", Enabled: true, Detail: "Bash qm hook pretool-bash"},
		{Kind: inventory.Plugin, Name: "alice@example.org", Enabled: true},
	}
	parked := []install.HookRef{{Event: "PostToolUse", Matcher: "Edit", Command: "qm hook go-fmt"}, {Event: "Stop", Command: "qm hook stop"}}
	got := itemRows(withDisabledHooks(items, parked, "settings.json"), inventory.Hook)
	want := [][4]string{
		{"PostToolUse", "disabled", "settings.json", "Edit qm hook go-fmt"},
		{"PreToolUse", "enabled", "", "Bash qm hook pretool-bash"},
		{"Stop", "disabled", "settings.json", "qm hook stop"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if n := len(withDisabledHooks(items, nil, "x")); n != 2 {
		t.Errorf("no parked hooks changed the list: %d", n)
	}
}

func TestRowActions(t *testing.T) {
	tests := []struct {
		it     inventory.Item
		toggle bool
		label  string
		file   bool
	}{
		{inventory.Item{Kind: inventory.Plugin, Enabled: true, Path: "s.json"}, true, "&Disable", false},
		{inventory.Item{Kind: inventory.Skill, Enabled: false, Path: "a/SKILL.md"}, true, "&Enable", true},
		{inventory.Item{Kind: inventory.Agent, Enabled: true, Path: "a.md"}, true, "&Disable", true},
		{inventory.Item{Kind: inventory.MCP, Enabled: true, Path: "s.json"}, true, "&Disable", false},
		{inventory.Item{Kind: inventory.Hook, Enabled: false}, true, "&Enable", false},
		{inventory.Item{Kind: inventory.File, Enabled: true, Path: "CLAUDE.md"}, false, "&Disable", true},
		{inventory.Item{Kind: inventory.File, Enabled: true}, false, "&Disable", false},
	}
	for _, tc := range tests {
		if got := canToggle(tc.it.Kind); got != tc.toggle {
			t.Errorf("%v canToggle = %v", tc.it, got)
		}
		if got := toggleLabel(tc.it); got != tc.label {
			t.Errorf("%v label = %q", tc.it, got)
		}
		if got := fileBacked(tc.it); got != tc.file {
			t.Errorf("%v fileBacked = %v", tc.it, got)
		}
	}
}

func TestSetEnabledHooks(t *testing.T) {
	dir := t.TempDir()
	claude, state := filepath.Join(dir, "claude"), filepath.Join(dir, "state")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	sp := filepath.Join(claude, "settings.json")
	src := `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"qm hook pretool-bash"}]}]}}`
	if err := os.WriteFile(sp, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	tg := target.Target{Kind: target.Local, Claude: claude, State: state}
	now := time.Unix(1700000000, 0)
	scanHooks := func() []inventory.Item {
		items, err := inventory.Scan(claude)
		if err != nil {
			t.Fatal(err)
		}
		parked, err := install.DisabledHooks(state)
		if err != nil {
			t.Fatal(err)
		}
		return kindItems(withDisabledHooks(items, parked, sp), inventory.Hook)
	}
	hs := scanHooks()
	if len(hs) != 1 || !hs[0].Enabled {
		t.Fatalf("before: %+v", hs)
	}
	if err := setEnabled(tg, hs[0], false, now); err != nil {
		t.Fatal(err)
	}
	if hs = scanHooks(); len(hs) != 1 || hs[0].Enabled {
		t.Fatalf("after disable: %+v", hs)
	}
	if err := setEnabled(tg, hs[0], true, now); err != nil {
		t.Fatal(err)
	}
	if hs = scanHooks(); len(hs) != 1 || !hs[0].Enabled {
		t.Fatalf("after enable: %+v", hs)
	}
	if err := setEnabled(tg, inventory.Item{Kind: inventory.File}, false, now); err == nil {
		t.Error("file toggle accepted")
	}
}

func TestDenials(t *testing.T) {
	now := time.Now()
	d := func(ts int64, rule, tool string) dlog.Event {
		return dlog.Event{TS: ts, Hook: "permission-denied", Verdict: dlog.AutoDenied, Rule: rule, Tool: tool}
	}
	labels, series := denials([]dlog.Event{
		d(now.Unix(), "b", "Edit"), d(now.Unix(), "a", "Bash"), d(now.Unix(), "b", "Bash"),
		d(now.AddDate(0, 0, -days-1).Unix(), "old", "Bash"),
	}, now)
	if !slices.Equal(labels, []string{"a", "b"}) || len(series) != 2 ||
		!slices.Equal(series[0].Values, []float64{1, 1}) || !slices.Equal(series[1].Values, []float64{0, 1}) {
		t.Errorf("labels %v series %+v", labels, series)
	}
}
