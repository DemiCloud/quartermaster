// Package policy loads and validates the quartermaster ladder policy
// (ladder.toml): hook windows, model tiers, and escalation limits.
package policy

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	toml "github.com/pelletier/go-toml/v2"
)

// Duration wraps time.Duration so TOML files can carry Go duration strings
// such as "30m" or "12h".
type Duration time.Duration

// D returns the wrapped time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// UnmarshalText implements encoding.TextUnmarshaler via time.ParseDuration.
func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	*d = Duration(parsed)
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(time.Duration(d).String()), nil
}

// Ladder holds the hook thresholds and exempt agents.
type Ladder struct {
	LocalWindow     Duration `toml:"local_window"`
	FreeWindow      Duration `toml:"free_window"`
	SkipLocalWindow Duration `toml:"skip_local_window"`
	ExemptAgents    []string `toml:"exempt_agents"`
}

// Tier is one rung of the model ladder.
type Tier struct {
	Name       string   `toml:"name"`
	Kind       string   `toml:"kind"`
	Models     []string `toml:"models"`
	Cost       float64  `toml:"cost"`
	For        []string `toml:"for"`
	Providers  []string `toml:"providers"`
	Spread     string   `toml:"spread"`
	PublicOnly bool     `toml:"public_only"`
	Model      string   `toml:"model"`
}

// Escalation holds retry and dispatch limits.
type Escalation struct {
	MaxAttemptsPerUnit int  `toml:"max_attempts_per_unit"`
	DispatchCap        int  `toml:"dispatch_cap"`
	RequireCheck       bool `toml:"require_check"`
}

// Policy is the full ladder policy.
type Policy struct {
	Ladder     Ladder     `toml:"ladder"`
	Tiers      []Tier     `toml:"tier"`
	Escalation Escalation `toml:"escalation"`
}

// Default returns the built-in policy.
func Default() Policy {
	return Policy{
		Ladder: Ladder{
			LocalWindow:     Duration(30 * time.Minute),
			FreeWindow:      Duration(30 * time.Minute),
			SkipLocalWindow: Duration(12 * time.Hour),
			ExemptAgents:    []string{"web-fetch", "claude-code-guide", "statusline-setup"},
		},
		Tiers: []Tier{
			{
				Name:   "local",
				Kind:   "ollama",
				Models: []string{"qwen3-coder:30b"},
				For:    []string{"read", "code-small"},
			},
			{
				Name:       "free",
				Kind:       "openai-compat",
				Providers:  []string{"gemini", "groq", "cloudflare"},
				Spread:     "least-used-today",
				PublicOnly: true,
			},
			{Name: "haiku", Kind: "claude-subagent", Model: "haiku"},
			{Name: "sonnet", Kind: "claude-subagent", Model: "sonnet"},
		},
		Escalation: Escalation{
			MaxAttemptsPerUnit: 3,
			DispatchCap:        20,
			RequireCheck:       true,
		},
	}
}

// Parse decodes a TOML policy from r. It starts from Default(): omitted keys
// keep their defaults, but a file that sets [[tier]] replaces the default
// tiers. Unknown keys are an error. The result is validated.
func Parse(r io.Reader) (Policy, error) {
	p := Default()

	// Decode into a helper so we can tell whether [[tier]] was present:
	// a nil pointer means the key was omitted.
	aux := struct {
		Ladder     Ladder     `toml:"ladder"`
		Tiers      *[]Tier    `toml:"tier"`
		Escalation Escalation `toml:"escalation"`
	}{
		Ladder:     p.Ladder,
		Escalation: p.Escalation,
	}

	dec := toml.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return Policy{}, err
	}
	if aux.Tiers != nil {
		p.Tiers = *aux.Tiers
	}
	p.Ladder = aux.Ladder
	p.Escalation = aux.Escalation

	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// Load reads the policy at path. A missing file yields Default(), nil;
// other errors are returned wrapped with the path.
func Load(path string) (Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Policy{}, fmt.Errorf("policy: open %s: %w", path, err)
	}
	defer f.Close()

	p, err := Parse(f)
	if err != nil {
		return Policy{}, fmt.Errorf("policy: %s: %w", path, err)
	}
	return p, nil
}

// DefaultPath returns $QM_POLICY if set, else $XDG_CONFIG_HOME/quartermaster/ladder.toml,
// else ~/.config/quartermaster/ladder.toml.
func DefaultPath() string {
	if v := os.Getenv("QM_POLICY"); v != "" {
		return v
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "quartermaster", "ladder.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".config", "quartermaster", "ladder.toml")
	}
	return filepath.Join(home, ".config", "quartermaster", "ladder.toml")
}

var allowedKinds = map[string]bool{
	"ollama":          true,
	"openai-compat":   true,
	"claude-subagent": true,
	"kaggle":          true,
}

var allowedSpreads = map[string]bool{
	"":                 true,
	"least-used-today": true,
	"fixed":            true,
}

// Validate checks the policy invariants. Error messages name the tier
// index and name where applicable.
func (p Policy) Validate() error {
	if p.Ladder.LocalWindow.D() <= 0 {
		return errors.New("policy: ladder.local_window must be > 0")
	}
	if p.Ladder.FreeWindow.D() <= 0 {
		return errors.New("policy: ladder.free_window must be > 0")
	}
	if p.Ladder.SkipLocalWindow.D() <= 0 {
		return errors.New("policy: ladder.skip_local_window must be > 0")
	}

	seen := make(map[string]int, len(p.Tiers))
	for i, t := range p.Tiers {
		if t.Name == "" {
			return fmt.Errorf("policy: tier[%d]: name must not be empty", i)
		}
		if prev, dup := seen[t.Name]; dup {
			return fmt.Errorf("policy: tier[%d] (%s): duplicate tier name (first at tier[%d])", i, t.Name, prev)
		}
		seen[t.Name] = i
		if !allowedKinds[t.Kind] {
			return fmt.Errorf("policy: tier[%d] (%s): kind %q not in {ollama, openai-compat, claude-subagent, kaggle}", i, t.Name, t.Kind)
		}
		if !allowedSpreads[t.Spread] {
			return fmt.Errorf("policy: tier[%d] (%s): spread %q not in {\"\", least-used-today, fixed}", i, t.Name, t.Spread)
		}
		if t.Kind == "claude-subagent" && t.Model == "" {
			return fmt.Errorf("policy: tier[%d] (%s): claude-subagent tier requires model", i, t.Name)
		}
	}

	if p.Escalation.MaxAttemptsPerUnit < 1 {
		return fmt.Errorf("policy: escalation.max_attempts_per_unit must be >= 1 (got %d)", p.Escalation.MaxAttemptsPerUnit)
	}
	if p.Escalation.DispatchCap < 1 {
		return fmt.Errorf("policy: escalation.dispatch_cap must be >= 1 (got %d)", p.Escalation.DispatchCap)
	}
	return nil
}
