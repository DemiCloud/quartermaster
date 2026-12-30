// Package policy loads and validates the quartermaster ladder policy
// (ladder.toml): hook windows, model tiers, and escalation limits.
package policy

import (
	"errors"
	"fmt"
	demibase "github.com/DemiCloud/DemiBase"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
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

// Ladder holds the hook thresholds and exempt agents. Window is how recently
// a required tier must have been tried; SkipWindow is how long a
// "skip-<tier>" marker excuses a tier.
type Ladder struct {
	Window       Duration `toml:"window"`
	SkipWindow   Duration `toml:"skip_window"`
	ExemptAgents []string `toml:"exempt_agents"`
	Shadow       bool     `toml:"shadow,omitempty"`       // log would_deny instead of denying
	Baseline     string   `toml:"baseline,omitempty"`     // tier whose price the offloaded work would otherwise have cost; empty disables savings
	BaselineIn   float64  `toml:"baseline_in,omitempty"`  // alternative to baseline: USD per million input tokens
	BaselineOut  float64  `toml:"baseline_out,omitempty"` // alternative to baseline: USD per million output tokens
}

// Backend is one configured connection: an instance of a backend class
// (a built-in adapter). Users name their backends and compose them into tiers.
// Secrets are never stored here: Credential and Account are references
// (store:NAME, env:NAME or cmd:COMMAND) resolved at call time.
type Backend struct {
	Name       string `toml:"name"`
	Class      string `toml:"class"`
	URL        string `toml:"url,omitempty"`
	Model      string `toml:"model,omitempty"`
	Credential string `toml:"credential,omitempty"`
	Account    string `toml:"account,omitempty"`
	PublicOnly bool   `toml:"public_only,omitempty"`
	MaxJobs    int    `toml:"max_jobs,omitempty"` // jobs run at once; 0 means 1
}

// Tier is a user-named group of backends. Tiers are tried in file order
// (first is highest priority); backends within a tier are picked per Spread.
// A Required tier must have been tried (fresh marker named after the tier,
// within Window or the ladder default) before a Claude Agent spawn.
type Tier struct {
	Name     string   `toml:"name"`
	Backends []string `toml:"backends"`
	Spread   string   `toml:"spread,omitempty"`
	For      []string `toml:"for,omitempty"`
	Required bool     `toml:"required,omitempty"`
	Window   Duration `toml:"window,omitempty"`
	PriceIn  float64  `toml:"price_in,omitempty"`  // USD per million input tokens; 0 means free or unpriced
	PriceOut float64  `toml:"price_out,omitempty"` // USD per million output tokens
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
	Backends   []Backend  `toml:"backend"`
	Tiers      []Tier     `toml:"tier"`
	Escalation Escalation `toml:"escalation"`
}

// Default returns the built-in policy.
func Default() Policy {
	return Policy{
		Ladder: Ladder{
			Window:       Duration(30 * time.Minute),
			SkipWindow:   Duration(12 * time.Hour),
			ExemptAgents: []string{"web-fetch", "claude-code-guide", "statusline-setup"},
		},
		Backends: []Backend{
			{Name: "local-ollama", Class: "ollama", URL: "http://localhost:11434", Model: "qwen3-coder:30b"},
			{Name: "gemini", Class: "openai", URL: "https://generativelanguage.googleapis.com/v1beta/openai/", Model: "gemini-flash-latest", Credential: "store:gemini", PublicOnly: true},
			{Name: "groq", Class: "openai", URL: "https://api.groq.com/openai/v1", Model: "llama-3.3-70b-versatile", Credential: "store:groq", PublicOnly: true},
			{Name: "workers-ai", Class: "cloudflare", Model: "@cf/qwen/qwen2.5-coder-32b-instruct", Credential: "store:cloudflare", Account: "store:cloudflare-account", PublicOnly: true},
			{Name: "claude-haiku", Class: "claude", Model: "haiku"},
			{Name: "claude-sonnet", Class: "claude", Model: "sonnet"},
		},
		Tiers: []Tier{
			{Name: "local", Backends: []string{"local-ollama"}, For: []string{"read", "code-small"}, Required: true},
			{Name: "free", Backends: []string{"gemini", "groq", "workers-ai"}, Spread: "least-used-today", Required: true},
			{Name: "haiku", Backends: []string{"claude-haiku"}},
			{Name: "sonnet", Backends: []string{"claude-sonnet"}},
		},
		Escalation: Escalation{
			MaxAttemptsPerUnit: 3,
			DispatchCap:        20,
			RequireCheck:       true,
		},
	}
}

// ladderFile is the on-disk shape. A nil Backends or Tiers means the key was
// omitted, so the default is kept.
type ladderFile struct {
	Ladder     Ladder     `toml:"ladder"`
	Backends   *[]Backend `toml:"backend"`
	Tiers      *[]Tier    `toml:"tier"`
	Escalation Escalation `toml:"escalation"`
}

func newLadderFile() (Policy, ladderFile) {
	p := Default()
	return p, ladderFile{Ladder: p.Ladder, Escalation: p.Escalation}
}

// finish merges a decoded file over the defaults and validates the result.
func (aux ladderFile) finish(p Policy) (Policy, error) {
	if aux.Backends != nil {
		p.Backends = *aux.Backends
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

// Parse decodes a TOML policy from r. It starts from Default(): omitted keys
// keep their defaults, but a file that sets [[backend]] or [[tier]] replaces
// the default backends or tiers. Unknown keys are an error. The result is
// validated.
func Parse(r io.Reader) (Policy, error) {
	p, aux := newLadderFile()
	dec := toml.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return Policy{}, err
	}
	return aux.finish(p)
}

// Load reads the policy at path (a UTF-8 BOM is tolerated, as Windows editors
// add one). A missing file yields Default(), nil; other errors are returned
// wrapped with the path.
func Load(path string) (Policy, error) {
	p, aux := newLadderFile()
	if err := demibase.LoadTOMLStrict(path, &aux); err != nil {
		return Policy{}, fmt.Errorf("policy: %w", err)
	}
	return aux.finish(p)
}

// DefaultPath returns $QM_POLICY if set, else $XDG_CONFIG_HOME/quartermaster/ladder.toml,
// else ~/.config/quartermaster/ladder.toml.
func DefaultPath() string {
	if v := os.Getenv("QM_POLICY"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if d, err := demibase.Find("quartermaster"); err == nil && d.Config != "" {
			return filepath.Join(d.Config, "ladder.toml")
		}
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

// classRequires lists the fields each backend class must set. Classes are
// the only fixed vocabulary; tiers and backends are user data.
var classRequires = map[string][]string{
	"ollama":     {"url", "model"},
	"llamacpp":   {"url"},
	"openai":     {"url", "model"},
	"cloudflare": {"model", "credential", "account"},
	"kaggle":     {"model"},
	"claude":     {"model"},
}

// Classes returns the supported backend class names, sorted.
func Classes() []string {
	out := make([]string, 0, len(classRequires))
	for c := range classRequires {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

var allowedSpreads = map[string]bool{
	"":                 true,
	"ordered":          true,
	"least-used-today": true,
	"least-busy":       true,
}

// validRef checks reference syntax only. The message never echoes the value,
// since a mistaken raw secret would otherwise end up in output.
func validRef(ref string) bool {
	scheme, arg, ok := strings.Cut(ref, ":")
	return ok && arg != "" && (scheme == "store" || scheme == "env" || scheme == "cmd")
}

func (b Backend) field(name string) string {
	switch name {
	case "url":
		return b.URL
	case "model":
		return b.Model
	case "credential":
		return b.Credential
	case "account":
		return b.Account
	}
	return ""
}

// Validate checks the policy invariants. Error messages name the tier
// index and name where applicable.
func (p Policy) Validate() error {
	if p.Ladder.Window.D() <= 0 {
		return errors.New("policy: ladder.window must be > 0")
	}
	if p.Ladder.SkipWindow.D() <= 0 {
		return errors.New("policy: ladder.skip_window must be > 0")
	}

	backends := make(map[string]bool, len(p.Backends))
	for i, b := range p.Backends {
		if b.Name == "" {
			return fmt.Errorf("policy: backend[%d]: name must not be empty", i)
		}
		if backends[b.Name] {
			return fmt.Errorf("policy: backend[%d] (%s): duplicate backend name", i, b.Name)
		}
		backends[b.Name] = true
		req, ok := classRequires[b.Class]
		if !ok {
			return fmt.Errorf("policy: backend[%d] (%s): class %q not in {%s}", i, b.Name, b.Class, strings.Join(Classes(), ", "))
		}
		for _, f := range req {
			if b.field(f) == "" {
				return fmt.Errorf("policy: backend[%d] (%s): class %s requires %s", i, b.Name, b.Class, f)
			}
		}
		if b.MaxJobs < 0 {
			return fmt.Errorf("policy: backend[%d] (%s): max_jobs must be >= 0", i, b.Name)
		}
		for _, ref := range []string{b.Credential, b.Account} {
			if ref != "" && !validRef(ref) {
				return fmt.Errorf("policy: backend[%d] (%s): reference must be store:NAME, env:NAME or cmd:COMMAND (never a raw secret)", i, b.Name)
			}
		}
	}

	tiers := make(map[string]bool, len(p.Tiers))
	owner := make(map[string]string, len(p.Backends)) // backend -> its tier
	for i, t := range p.Tiers {
		if t.Name == "" {
			return fmt.Errorf("policy: tier[%d]: name must not be empty", i)
		}
		if tiers[t.Name] {
			return fmt.Errorf("policy: tier[%d] (%s): duplicate tier name", i, t.Name)
		}
		tiers[t.Name] = true
		if strings.ContainsAny(t.Name, `/\`) || t.Name == "." || t.Name == ".." {
			return fmt.Errorf("policy: tier[%d] (%s): name is used as a marker file and must not contain path separators", i, t.Name)
		}
		if t.PriceIn < 0 || t.PriceOut < 0 {
			return fmt.Errorf("policy: tier[%d] (%s): price_in and price_out must be >= 0", i, t.Name)
		}
		if t.Window.D() < 0 {
			return fmt.Errorf("policy: tier[%d] (%s): window must be >= 0", i, t.Name)
		}
		if !allowedSpreads[t.Spread] {
			return fmt.Errorf("policy: tier[%d] (%s): spread %q not in {ordered, least-used-today, least-busy}", i, t.Name, t.Spread)
		}
		if len(t.Backends) == 0 {
			return fmt.Errorf("policy: tier[%d] (%s): needs at least one backend", i, t.Name)
		}
		for _, name := range t.Backends {
			if !backends[name] {
				return fmt.Errorf("policy: tier[%d] (%s): unknown backend %q", i, t.Name, name)
			}
			if in, ok := owner[name]; ok {
				return fmt.Errorf("policy: tier[%d] (%s): backend %q is already in tier %q", i, t.Name, name, in)
			}
			owner[name] = t.Name
		}
	}

	if p.Ladder.Baseline != "" && !tiers[p.Ladder.Baseline] {
		return fmt.Errorf("policy: ladder.baseline %q is not a tier", p.Ladder.Baseline)
	}
	if p.Ladder.BaselineIn < 0 || p.Ladder.BaselineOut < 0 {
		return fmt.Errorf("policy: ladder.baseline_in and baseline_out must be >= 0")
	}
	if p.Ladder.Baseline != "" && (p.Ladder.BaselineIn > 0 || p.Ladder.BaselineOut > 0) {
		return fmt.Errorf("policy: ladder.baseline and ladder.baseline_in/baseline_out are alternatives; set one")
	}
	if p.Escalation.MaxAttemptsPerUnit < 1 {
		return fmt.Errorf("policy: escalation.max_attempts_per_unit must be >= 1 (got %d)", p.Escalation.MaxAttemptsPerUnit)
	}
	if p.Escalation.DispatchCap < 1 {
		return fmt.Errorf("policy: escalation.dispatch_cap must be >= 1 (got %d)", p.Escalation.DispatchCap)
	}
	return nil
}
