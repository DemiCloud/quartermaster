package policy

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDefaultValidates(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("Default().Validate() = %v, want nil", err)
	}
}

func TestParseEmptyEqualsDefault(t *testing.T) {
	got, err := Parse(strings.NewReader(""))
	if err != nil {
		t.Fatalf("Parse(\"\") error: %v", err)
	}
	want := Default()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse(\"\") = %+v, want Default() %+v", got, want)
	}
}

func TestParsePartialOverrideKeepsOtherDefaults(t *testing.T) {
	const doc = `
[ladder]
local_window = "45m"

[escalation]
dispatch_cap = 7
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if got.Ladder.LocalWindow.D() != 45*time.Minute {
		t.Errorf("LocalWindow = %v, want 45m", got.Ladder.LocalWindow.D())
	}
	if got.Ladder.FreeWindow.D() != 30*time.Minute {
		t.Errorf("FreeWindow = %v, want default 30m", got.Ladder.FreeWindow.D())
	}
	if got.Ladder.SkipLocalWindow.D() != 12*time.Hour {
		t.Errorf("SkipLocalWindow = %v, want default 12h", got.Ladder.SkipLocalWindow.D())
	}
	wantExempt := []string{"web-fetch", "claude-code-guide", "statusline-setup"}
	if !reflect.DeepEqual(got.Ladder.ExemptAgents, wantExempt) {
		t.Errorf("ExemptAgents = %v, want default %v", got.Ladder.ExemptAgents, wantExempt)
	}
	if !reflect.DeepEqual(got.Tiers, Default().Tiers) {
		t.Errorf("Tiers = %+v, want defaults", got.Tiers)
	}
	if got.Escalation.DispatchCap != 7 {
		t.Errorf("DispatchCap = %d, want 7", got.Escalation.DispatchCap)
	}
	if got.Escalation.MaxAttemptsPerUnit != 3 {
		t.Errorf("MaxAttemptsPerUnit = %d, want default 3", got.Escalation.MaxAttemptsPerUnit)
	}
	if !got.Escalation.RequireCheck {
		t.Error("RequireCheck = false, want default true")
	}
}

func TestParseTiersReplaced(t *testing.T) {
	const doc = `
[[tier]]
name  = "solo"
kind  = "kaggle"
cost  = 2.5
for   = ["read"]
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	want := []Tier{{Name: "solo", Kind: "kaggle", Cost: 2.5, For: []string{"read"}}}
	if !reflect.DeepEqual(got.Tiers, want) {
		t.Fatalf("Tiers = %+v, want %+v", got.Tiers, want)
	}
	if !reflect.DeepEqual(got.Ladder, Default().Ladder) {
		t.Errorf("Ladder = %+v, want defaults", got.Ladder)
	}
}

func TestParseRejects(t *testing.T) {
	cases := []struct {
		name string
		doc  string
	}{
		{
			name: "unknown top-level key",
			doc:  `bogus = 1`,
		},
		{
			name: "unknown key inside [[tier]]",
			doc: `
[[tier]]
name  = "solo"
kind  = "ollama"
bogus = 1
`,
		},
		{
			name: "bad duration",
			doc: `
[ladder]
local_window = "banana"
`,
		},
		{
			name: "duplicate tier name",
			doc: `
[[tier]]
name = "dup"
kind = "ollama"

[[tier]]
name = "dup"
kind = "kaggle"
`,
		},
		{
			name: "bad kind",
			doc: `
[[tier]]
name = "solo"
kind = "wat"
`,
		},
		{
			name: "bad spread",
			doc: `
[[tier]]
name   = "solo"
kind   = "openai-compat"
spread = "round-robin"
`,
		},
		{
			name: "claude-subagent without model",
			doc: `
[[tier]]
name = "sub"
kind = "claude-subagent"
`,
		},
		{
			name: "empty tier name",
			doc: `
[[tier]]
kind = "ollama"
`,
		},
		{
			name: "zero max_attempts_per_unit",
			doc: `
[escalation]
max_attempts_per_unit = 0
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(tc.doc)); err == nil {
				t.Fatalf("Parse(%q) succeeded, want error", tc.doc)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.toml")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load(missing) error: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("Load(missing) = %+v, want Default()", got)
	}
}

func TestLoadRealFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ladder.toml")
	doc := `
[ladder]
local_window = "1h"

[[tier]]
name  = "local"
kind  = "ollama"
models = ["qwen3-coder:30b"]
`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	if got.Ladder.LocalWindow.D() != time.Hour {
		t.Errorf("LocalWindow = %v, want 1h", got.Ladder.LocalWindow.D())
	}
	if got.Ladder.FreeWindow.D() != 30*time.Minute {
		t.Errorf("FreeWindow = %v, want default 30m", got.Ladder.FreeWindow.D())
	}
	if len(got.Tiers) != 1 || got.Tiers[0].Name != "local" {
		t.Errorf("Tiers = %+v, want single local tier", got.Tiers)
	}
}

func TestLoadBadFileWrapsPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(path, []byte("bogus = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load(bad file) succeeded, want error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error %q does not contain path %q", err, path)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Run("QM_POLICY wins", func(t *testing.T) {
		t.Setenv("QM_POLICY", "/custom/ladder.toml")
		t.Setenv("XDG_CONFIG_HOME", "/xdg")
		if got := DefaultPath(); got != "/custom/ladder.toml" {
			t.Fatalf("DefaultPath() = %q, want /custom/ladder.toml", got)
		}
	})
	t.Run("XDG_CONFIG_HOME", func(t *testing.T) {
		t.Setenv("QM_POLICY", "")
		t.Setenv("XDG_CONFIG_HOME", "/xdg")
		want := filepath.Join("/xdg", "quartermaster", "ladder.toml")
		if got := DefaultPath(); got != want {
			t.Fatalf("DefaultPath() = %q, want %q", got, want)
		}
	})
	t.Run("home fallback", func(t *testing.T) {
		t.Setenv("QM_POLICY", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("no home dir: %v", err)
		}
		want := filepath.Join(home, ".config", "quartermaster", "ladder.toml")
		if got := DefaultPath(); got != want {
			t.Fatalf("DefaultPath() = %q, want %q", got, want)
		}
	})
}

func TestDurationRoundTrip(t *testing.T) {
	var d Duration
	if err := d.UnmarshalText([]byte("1h30m")); err != nil {
		t.Fatalf("UnmarshalText: %v", err)
	}
	if d.D() != 90*time.Minute {
		t.Fatalf("D() = %v, want 1h30m", d.D())
	}
	text, err := d.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText: %v", err)
	}
	if string(text) != "1h30m0s" {
		t.Fatalf("MarshalText = %q, want 1h30m0s", text)
	}
	if err := d.UnmarshalText([]byte("nope")); err == nil {
		t.Fatal("UnmarshalText(bad) succeeded, want error")
	}
}
