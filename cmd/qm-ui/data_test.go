package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/inventory"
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
		{inventory.Plugin, [][4]string{{"alice@example.org", "on", "settings.json", ""}, {"bob@example.org", "off", "settings.json", ""}}},
		{inventory.Skill, [][4]string{{"pickup", "on", "skills/pickup", ""}}},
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
	// /bin/echo stands in for qm: it prints the arguments it is given.
	got, err := simulate("/bin/echo", "Bash", "ls")
	if err != nil || !strings.Contains(got, "simulate -t Bash -c ls") {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := simulate("/bin/echo", " ", "x"); err == nil {
		t.Error("empty tool: want error")
	}
	if _, err := simulate("/nonexistent/qm", "Bash", "ls"); err == nil {
		t.Error("missing binary: want error")
	}
}
