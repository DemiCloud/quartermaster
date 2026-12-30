package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/demicloud/quartermaster/internal/policy"
)

func TestClaudeAgents(t *testing.T) {
	dir, state := filepath.Join(t.TempDir(), "agents"), t.TempDir()
	p := policy.Default()
	sync := func(want map[string][]byte) agentPlan {
		t.Helper()
		plan, err := planAgents(dir, state, want)
		if err != nil {
			t.Fatal(err)
		}
		if err := plan.apply(); err != nil {
			t.Fatal(err)
		}
		return plan
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	files := func() map[string][]byte {
		t.Helper()
		f, err := agentFiles(p)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	sync(files())
	if got := read("qm-claude-sonnet.md"); !strings.Contains(got, "model: sonnet\n") || !strings.Contains(got, "after qm-claude-haiku failed") {
		t.Fatalf("sonnet agent:\n%s", got)
	}
	if plan := sync(files()); !plan.empty() {
		t.Fatalf("second install changes %s", plan)
	}

	// An edited file and one qm never wrote are left alone; a dropped rung goes.
	edited := filepath.Join(dir, "qm-claude-haiku.md")
	if err := os.WriteFile(edited, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.Tiers = p.Tiers[:3]
	plan := sync(files())
	if read("qm-claude-haiku.md") != "mine" || len(plan.kept) != 1 || read("qm-claude-sonnet.md") != "" {
		t.Fatalf("after dropping sonnet: %s", plan)
	}
	sync(nil)
	if read("qm-claude-haiku.md") != "mine" {
		t.Fatal("remove took an edited file")
	}

	p.Backends[4].Model = "x\ntools: all"
	if _, err := agentFiles(p); err == nil {
		t.Fatal("a model with a newline was accepted")
	}
}
