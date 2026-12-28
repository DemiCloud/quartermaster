package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/demicloud/quartermaster/internal/policy"
)

func TestLadderEditAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ladder.toml")
	const src = "# my ladder\n\n[ladder]\nbaseline = \"free\"\n"
	if err := os.WriteFile(path, []byte(src), 0o640); err != nil {
		t.Fatal(err)
	}
	d, err := loadLadder(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.renameTier(d.tierIndex("free"), "cheap"); err != nil {
		t.Fatal(err)
	}
	if err := d.addTier("mine"); err != nil {
		t.Fatal(err)
	}
	if err := d.save(dir, time.Unix(0, 0)); err == nil {
		t.Fatal("saved a tier with no endpoint")
	}
	b := policy.Backend{Name: "box", Class: "ollama", URL: "http://example.com:11434", Model: "m"}
	if err := d.putBackend(-1, b, map[string]bool{"mine": true}); err != nil {
		t.Fatal(err)
	}
	d.moveTier(d.tierIndex("mine"), -1)
	b.Name = "box2"
	if err := d.putBackend(d.backendIndex("box"), b, nil); err != nil {
		t.Fatal(err)
	}
	d.removeTier(d.tierIndex("haiku"))
	d.removeBackend(d.backendIndex("claude-haiku"))
	if err := d.save(dir, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}

	got, err := loadLadder(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.P.Ladder.Baseline != "cheap" {
		t.Errorf("baseline = %q", got.P.Ladder.Baseline)
	}
	var names []string
	for _, tr := range got.P.Tiers {
		names = append(names, tr.Name)
	}
	if want := []string{"local", "cheap", "mine", "sonnet"}; !slices.Equal(names, want) {
		t.Errorf("tiers = %v, want %v", names, want)
	}
	if i := got.tierIndex("mine"); i < 0 || !slices.Equal(got.P.Tiers[i].Backends, []string{"box2"}) {
		t.Errorf("tiers = %+v", got.P.Tiers)
	}
	out, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(out), "# my ladder\n") {
		t.Errorf("header lost:\n%s", out)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	if baks, _ := filepath.Glob(filepath.Join(dir, "backups", "*-ladder.toml")); len(baks) != 1 {
		t.Errorf("backups = %v", baks)
	}

	if err := os.WriteFile(path, []byte(src), 0o640); err != nil {
		t.Fatal(err)
	}
	got.Dirty = true
	if err := got.save(dir, time.Unix(1, 0)); err == nil {
		t.Error("overwrote a file that changed on disk")
	}
}

func TestPutBackendRejects(t *testing.T) {
	d := &ladderDoc{P: policy.Default()}
	for name, b := range map[string]policy.Backend{
		"no name":    {Class: "claude", Model: "haiku"},
		"duplicate":  {Name: "groq", Class: "claude", Model: "haiku"},
		"raw secret": {Name: "x", Class: "claude", Model: "haiku", Credential: "abc123"},
		"no model":   {Name: "x", Class: "ollama", URL: "http://example.com"},
	} {
		if err := d.putBackend(-1, b, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
