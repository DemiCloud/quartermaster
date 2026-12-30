package policy

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
window = "45m"

[escalation]
dispatch_cap = 7
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if got.Ladder.Window.D() != 45*time.Minute {
		t.Errorf("Window = %v, want 45m", got.Ladder.Window.D())
	}
	if got.Ladder.SkipWindow.D() != 12*time.Hour {
		t.Errorf("SkipWindow = %v, want default 12h", got.Ladder.SkipWindow.D())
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
[[backend]]
name  = "box"
class = "kaggle"
model = "qwen"

[[tier]]
name     = "solo"
backends = ["box"]
for      = ["read"]
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	wantB := []Backend{{Name: "box", Class: "kaggle", Model: "qwen"}}
	wantT := []Tier{{Name: "solo", Backends: []string{"box"}, For: []string{"read"}}}
	if !reflect.DeepEqual(got.Backends, wantB) {
		t.Fatalf("Backends = %+v, want %+v", got.Backends, wantB)
	}
	if !reflect.DeepEqual(got.Tiers, wantT) {
		t.Fatalf("Tiers = %+v, want %+v", got.Tiers, wantT)
	}
	if !reflect.DeepEqual(got.Ladder, Default().Ladder) {
		t.Errorf("Ladder = %+v, want defaults", got.Ladder)
	}
}

func TestParseTierOrderIsPriority(t *testing.T) {
	const doc = `
[[backend]]
name = "a"
class = "claude"
model = "haiku"
[[backend]]
name = "b"
class = "claude"
model = "sonnet"
[[backend]]
name = "c"
class = "claude"
model = "opus"

[[tier]]
name = "second-named-first"
backends = ["b", "a"]
[[tier]]
name = "last"
backends = ["c"]
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if got.Tiers[0].Name != "second-named-first" || got.Tiers[1].Name != "last" {
		t.Errorf("tier order = %v", got.Tiers)
	}
	if !reflect.DeepEqual(got.Tiers[0].Backends, []string{"b", "a"}) {
		t.Errorf("backend order = %v", got.Tiers[0].Backends)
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
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "t"
backends = ["o"]
bogus = 1
`,
		},
		{
			name: "bad duration",
			doc: `
[ladder]
window = "banana"
`,
		},
		{
			name: "duplicate tier name",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "dup"
backends = ["o"]
[[tier]]
name = "dup"
backends = ["o"]
`,
		},
		{
			name: "duplicate backend name",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
`,
		},
		{
			name: "bad class",
			doc: `
[[backend]]
name = "x"
class = "wat"
`,
		},
		{
			name: "class missing required field",
			doc: `
[[backend]]
name = "x"
class = "cloudflare"
model = "m"
`,
		},
		{
			name: "bad spread",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "t"
backends = ["o"]
spread = "fixed"
`,
		},
		{
			name: "tier without backends",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "t"
`,
		},
		{
			name: "tier references unknown backend",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "t"
backends = ["nope"]
`,
		},
		{
			name: "backend listed twice in tier",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
name = "t"
backends = ["o", "o"]
`,
		},
		{
			name: "empty tier name",
			doc: `
[[backend]]
name = "o"
class = "ollama"
url = "http://localhost:11434"
model = "m"
[[tier]]
backends = ["o"]
`,
		},
		{
			name: "empty backend name",
			doc: `
[[backend]]
class = "claude"
model = "m"
`,
		},
		{
			name: "raw secret instead of reference",
			doc: `
[[backend]]
name = "x"
class = "claude"
model = "m"
credential = "sk-abc123"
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
window = "1h"

[[backend]]
name  = "local"
class = "llamacpp"
url   = "http://localhost:8080"

[[tier]]
name     = "local"
backends = ["local"]
`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	if got.Ladder.Window.D() != time.Hour {
		t.Errorf("Window = %v, want 1h", got.Ladder.Window.D())
	}
	if got.Ladder.SkipWindow.D() != 12*time.Hour {
		t.Errorf("SkipWindow = %v, want default 12h", got.Ladder.SkipWindow.D())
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
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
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

func TestParsePricesAndBaseline(t *testing.T) {
	const backends = `
[[backend]]
name = "claude-sonnet"
class = "claude"
model = "sonnet"
`
	tests := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{"valid", "[ladder]\nbaseline = \"sonnet\"\n" + backends + "[[tier]]\nname = \"sonnet\"\nbackends = [\"claude-sonnet\"]\nprice_in = 3\nprice_out = 15\n", ""},
		{"baseline not a tier", "[ladder]\nbaseline = \"nope\"\n" + backends + "[[tier]]\nname = \"sonnet\"\nbackends = [\"claude-sonnet\"]\n", "not a tier"},
		{"negative price", backends + "[[tier]]\nname = \"sonnet\"\nbackends = [\"claude-sonnet\"]\nprice_in = -1\n", "must be >= 0"},
		{"negative baseline price", "[ladder]\nbaseline_in = -1\n" + backends + "[[tier]]\nname = \"sonnet\"\nbackends = [\"claude-sonnet\"]\n", "must be >= 0"},
		{"baseline tier and price pair", "[ladder]\nbaseline = \"sonnet\"\nbaseline_in = 1\n" + backends + "[[tier]]\nname = \"sonnet\"\nbackends = [\"claude-sonnet\"]\n", "alternatives"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(strings.NewReader(tc.doc))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.Ladder.Baseline != "sonnet" || p.Tiers[0].PriceIn != 3 || p.Tiers[0].PriceOut != 15 {
				t.Errorf("got baseline %q tier %+v", p.Ladder.Baseline, p.Tiers[0])
			}
		})
	}
}

func TestParseDeepSeekTierBetweenFreeAndHaiku(t *testing.T) {
	const doc = `
[[backend]]
name = "gemini"
class = "openai"
url = "https://generativelanguage.googleapis.com/v1beta/openai/"
model = "gemini-flash-latest"
credential = "store:gemini"
public_only = true
[[backend]]
name = "deepseek"
class = "openai"
url = "https://api.deepseek.com"
model = "deepseek-flash"
credential = "store:deepseek"
public_only = true
[[backend]]
name = "claude-haiku"
class = "claude"
model = "haiku"

[[tier]]
name = "free"
backends = ["gemini"]
required = true
[[tier]]
name = "cheap"
backends = ["deepseek"]
[[tier]]
name = "haiku"
backends = ["claude-haiku"]
`
	got, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	var names []string
	for _, tier := range got.Tiers {
		names = append(names, tier.Name)
	}
	if want := []string{"free", "cheap", "haiku"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("tier order = %v, want %v", names, want)
	}
	for _, b := range got.Backends {
		if b.Name == "deepseek" && !b.PublicOnly {
			t.Fatal("deepseek backend must be public_only")
		}
	}
}

func TestLoadToleratesBOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ladder.toml")
	if err := os.WriteFile(path, []byte("\ufeff[ladder]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("BOM file: %v", err)
	}
}
