// Package dlog implements an append-only JSONL delegation log:
// one JSON object per line.
package dlog

import (
	"encoding/json"
	demibase "github.com/DemiCloud/DemiBase"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Event is one delegation-log entry.
type Event struct {
	TS        int64   `json:"ts"`
	Tier      string  `json:"tier"` // local gemini groq cloudflare kaggle claude-sub free-ask
	CWD       string  `json:"cwd,omitempty"`
	Model     string  `json:"model,omitempty"`
	Agent     string  `json:"agent,omitempty"`
	AgentID   string  `json:"agent_id,omitempty"` // Claude Code's id for one subagent run; on claude-sub rows (async spawns) and rework hook events
	Cmd       string  `json:"cmd,omitempty"`
	OK        *bool   `json:"ok,omitempty"` // nil means true
	Tin       int64   `json:"tin,omitempty"`
	Tout      int64   `json:"tout,omitempty"`
	Total     int64   `json:"total,omitempty"`
	Secs      float64 `json:"secs,omitempty"`
	Skipped   string  `json:"skipped,omitempty"` // why a backend was passed over: cooldown, public_only, unsupported, credential
	Escalated bool    `json:"escalated,omitempty"`
	ID        string  `json:"id,omitempty"`       // delegation id shared by every event of one run
	Class     string  `json:"class,omitempty"`    // task class declared by the caller (read, code-small, ...)
	Sup       string  `json:"sup,omitempty"`      // supervisor model that issued the delegation, self-reported by the caller
	Outcome   string  `json:"outcome,omitempty"`  // accepted, reworked or rejected; reported after the fact
	Verified  *bool   `json:"verified,omitempty"` // outcome events: the check command exited 0, as run by qm
	CheckBy   string  `json:"check_by,omitempty"` // who wrote the check: preexisting, supervisor or worker
	Method    string  `json:"method,omitempty"`   // outcome events: how it was judged, explicit or inferred
	Tool      string  `json:"tool,omitempty"`     // tool name, on auto_denied events; never its input
	Hook      string  `json:"hook,omitempty"`     // hook name (pretool-bash, ...); set only on hook events
	Verdict   string  `json:"verdict,omitempty"`  // deny, bypass, error, ...; set only on hook events
	Rule      string  `json:"rule,omitempty"`     // rule that denied or would have denied; hook events only
	Err       string  `json:"err,omitempty"`      // short error text for verdict error; never tool input
}

// Hook verdicts. Plain allows are not logged: they are the overwhelming majority.
const (
	Deny       = "deny"
	Error      = "error"
	Would      = "would_deny"  // shadow mode: the hook would have denied but let the call through
	Bypass     = "bypass"      // allowed only via an escape hatch: builtin-insufficient comment, ladder-ack, skip marker
	AutoDenied = "auto_denied" // Claude Code auto mode denied a tool call; Rule is the reason label
	Rework     = "rework"      // inferred, weak: the main session re-edited a path a subagent edited minutes before
)

// Outcomes a caller may report for a delegation.
const (
	Accepted = "accepted"
	Reworked = "reworked"
	Rejected = "rejected"
)

// ValidOutcome reports whether s is one of the reportable outcomes.
func ValidOutcome(s string) bool { return s == Accepted || s == Reworked || s == Rejected }

// How an outcome was judged. Inferred is the weakest signal; readers must
// never mix it with explicit reports unlabeled.
const (
	MethodExplicit = "explicit"
	MethodInferred = "inferred"
)

// Authors of a check command.
const (
	CheckPreexisting = "preexisting"
	CheckSupervisor  = "supervisor"
	CheckWorker      = "worker"
)

// ValidCheckBy reports whether s names a known check author.
func ValidCheckBy(s string) bool {
	return s == CheckPreexisting || s == CheckSupervisor || s == CheckWorker
}

// ValidClass reports whether s is a usable task class: empty, or 1-24 chars of
// a-z, 0-9, '-' and '_'. The shape keeps stats tidy and stops prompt text
// leaking into the log through the class.
func ValidClass(s string) bool {
	if len(s) > 24 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// ValidSup reports whether s is a usable supervisor label; same shape as a class.
func ValidSup(s string) bool { return ValidClass(s) }

// HasID reports whether ev holds a delegation run with this id.
func HasID(ev []Event, id string) bool {
	for _, e := range ev {
		if e.ID == id && e.Outcome == "" {
			return true
		}
	}
	return false
}

// Failed reports whether the event explicitly recorded a failure.
func (e Event) Failed() bool { return e.OK != nil && !*e.OK }

// DefaultPath returns $QM_LOG if set, else ~/.local/share/delegation/log.jsonl.
func DefaultPath() string {
	if p := os.Getenv("QM_LOG"); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		if d, err := demibase.Find("quartermaster"); err == nil && d.Data != "" {
			return filepath.Join(d.Data, "delegation", "log.jsonl")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".local", "share", "delegation", "log.jsonl")
	}
	return filepath.Join(home, ".local", "share", "delegation", "log.jsonl")
}

// Append appends e as one JSON line to path, creating parent dirs as needed.
// If e.TS is 0 it is set to the current Unix time. The line is written with a
// single Write call on a file opened O_APPEND|O_CREATE|O_WRONLY 0o600 (new dirs 0o700).
func Append(path string, e Event) error {
	if e.TS == 0 {
		e.TS = time.Now().Unix()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(b)
	return err
}

// ReadAll reads every valid event from path. A missing file yields nil, nil.
// Blank and malformed lines are skipped silently.
func ReadAll(path string) ([]Event, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Event
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e Event
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// Since returns the events with TS strictly greater than cutoff.
func Since(ev []Event, cutoff int64) []Event {
	var out []Event
	for _, e := range ev {
		if e.TS > cutoff {
			out = append(out, e)
		}
	}
	return out
}
