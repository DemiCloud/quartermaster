// Command qm is the quartermaster CLI: hooks, stats and (later) MCP.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/hook"
	"github.com/demicloud/quartermaster/internal/policy"
	"github.com/demicloud/quartermaster/internal/rules"
	"github.com/demicloud/quartermaster/internal/stats"
	"github.com/demicloud/quartermaster/internal/transcript"
	"github.com/demicloud/quartermaster/internal/version"
)

const usage = `qm - Claude Code orchestration control plane
usage: qm <command> [flags]

commands:
  hook permission-denied PermissionDenied record auto mode denials (stdin JSON)
  hook pretool-agent   PreToolUse ladder check (stdin JSON)
  hook posttool        PostToolUse usage recorder (stdin JSON)
  hook pretool-edit    PreToolUse per-language rules (stdin JSON)
  hook pretool-bash    PreToolUse deny shell file I/O (stdin JSON)
  hook pretool-file    PreToolUse Read/Edit/Write checkpoint (stdin JSON)
  hook autonomous-start  UserPromptSubmit arm/disarm autonomous mode (stdin JSON)
  hook autonomous-stop   Stop: keep working while autonomous mode is armed (stdin JSON)
  hook checkpoint-stop   Stop: write a handoff at large context (stdin JSON)
  hook go-fmt            PostToolUse: gofmt the edited .go file (stdin JSON)
  hook go-check          Stop: vet, lint, test changed Go packages (stdin JSON)
  hook session-handoff   SessionStart: inject .scratch/HANDOFF.md; --wake resumes it (stdin JSON)
  rules list|add|edit  manage per-language rules
  lint context         check CLAUDE.md/AGENTS.md size and duplicate lines
  delegate             run stdin prompt down the tier ladder
  outcome              record a delegation's outcome (accepted|reworked|rejected)
  batch                run a Python script on a free Kaggle kernel
  mcp                  serve the delegate tools over MCP stdio
  inventory            list skills, agents, plugins, MCP servers, hooks
  stats                delegation report
  policy check         validate ladder.toml
  policy simulate      dry-run the hooks on a tool call
  auth set|list|rm     manage backend credentials
  install              add qm hooks to settings.json
  uninstall            remove only what qm installed
  doctor               check installed hooks
  version              print version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, usage)
		return 2
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(out, version.Print())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	case "delegate":
		return runDelegate(args[1:], in, out, errw)
	case "outcome":
		return runOutcome(args[1:], out, errw)
	case "batch":
		return runBatch(args[1:], out, errw)
	case "mcp":
		return runMCP(args[1:], in, out, errw)
	case "inventory":
		return runInventory(args[1:], out, errw)
	case "stats":
		return runStats(args[1:], out, errw)
	case "install", "uninstall", "doctor":
		return runInstall(args[0], args[1:], out, errw)
	case "auth":
		return runAuth(args[1:], in, out, errw)
	case "policy":
		return runPolicy(args[1:], in, out, errw)
	case "rules":
		return runRules(args[1:], out, errw)
	case "lint":
		return runLint(args[1:], out, errw)
	case "hook":
		return runHook(args[1:], in, out)
	}
	fmt.Fprint(errw, usage)
	return 2
}

func runStats(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("stats", pflag.ContinueOnError)
	fs.SetOutput(errw)
	days := fs.IntP("days", "d", 14, "window in days")
	byProject := fs.BoolP("project", "p", false, "per-project table")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm stats - delegation report")
		fmt.Fprintln(errw, "usage: qm stats [-d DAYS] [-p]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	ev, err := dlog.ReadAll(dlog.DefaultPath())
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	cutoff := time.Now().Add(-time.Duration(*days) * 24 * time.Hour).Unix()
	opt := statsOptions(loadPolicy())
	opt.Usage = claudeUsage(time.Unix(cutoff, 0))
	stats.Render(out, dlog.Since(ev, cutoff), *byProject, opt)
	return 0
}

// claudeUsage totals Claude token use from session transcripts; it fails soft.
func claudeUsage(since time.Time) []stats.ModelUse {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".claude")
	}
	rows, err := transcript.Scan(filepath.Join(dir, "projects"), since)
	if err != nil {
		return nil
	}
	use := make([]stats.ModelUse, len(rows))
	for i, r := range rows {
		use[i] = stats.ModelUse{Model: r.Model, Sub: r.Sub, Msgs: r.Msgs,
			In: r.In, CacheWrite: r.CacheWrite, CacheRead: r.CacheRead, Out: r.Out}
	}
	return use
}

// runHook fails open: any error exits 0 with no output.
func runHook(args []string, in io.Reader, out io.Writer) (rc int) {
	if len(args) == 0 {
		return 0
	}
	name := args[0]
	defer func() {
		if r := recover(); r != nil {
			hookEvent(name, dlog.Error, "", fmt.Sprint("panic: ", r))
			rc = 0
		}
	}()
	inp, err := hook.ParseInput(in)
	if err != nil {
		hookEvent(name, dlog.Error, "", "parse input: "+err.Error())
		return 0
	}
	shadow := loadPolicy().Ladder.Shadow
	verdict := func(d *hook.Decision, bypassed bool) {
		switch {
		case d != nil && shadow:
			hookEvent(name, dlog.Would, d.Rule, "")
		case d != nil:
			hookEvent(name, dlog.Deny, d.Rule, "")
			out.Write(d.JSON())
		case bypassed:
			hookEvent(name, dlog.Bypass, "", "")
		}
	}
	switch name {
	case "pretool-agent", "pretool-bash", "pretool-file":
		d, bypassed, _ := pretoolDecide(name, inp, filepath.Join(stateDefault(), "ladder-reads"))
		verdict(d, bypassed)
		if name == "pretool-file" && d == nil {
			if id := hook.TouchCheck(inp, hook.Touch{StateDir: filepath.Join(stateDefault(), "ladder-touch")}); id != "" {
				_ = dlog.Append(dlog.DefaultPath(), dlog.Event{Hook: name, Verdict: dlog.Rework, Rule: "same-path", AgentID: id})
			}
		}
	case "permission-denied":
		// Record only: no output, so the denial stands and no retry is asked for.
		_ = dlog.Append(dlog.DefaultPath(), hook.Denied(inp))
	case "pretool-edit":
		t, err := editRules(inp)
		if err != nil {
			hookEvent(name, dlog.Error, "", "rules: "+err.Error())
		}
		if t != "" {
			out.Write(hook.ContextJSON(t))
		}
	case "autonomous-start":
		out.Write(hook.AutonomousStart(inp, sessionConfig()))
	case "autonomous-stop":
		out.Write(hook.AutonomousStop(inp, sessionConfig()))
	case "checkpoint-stop":
		out.Write(hook.CheckpointStop(inp, sessionConfig()))
	case "session-handoff":
		if len(args) > 1 && args[1] == "--wake" {
			// asyncRewake: exit 2 starts a turn with this output.
			if t := hook.HandoffText(inp, sessionConfig()); t != "" {
				io.WriteString(out, t)
				return 2
			}
			return 0
		}
		out.Write(hook.HandoffStart(inp, sessionConfig()))
	case "go-fmt":
		hook.GoFmt(inp)
	case "go-check":
		out.Write(hook.GoCheckStop(inp, hook.GoCheck{StateDir: stateDefault()}))
	case "posttool":
		if err := hook.Record(inp, dlog.DefaultPath()); err != nil {
			hookEvent(name, dlog.Error, "", "record: "+err.Error())
		}
	}
	return 0
}

// sessionConfig builds the session-hook settings; QM_CHECKPOINT_MIN (tokens),
// QM_CHECKPOINT_ANY (tokens) and QM_CHECKPOINT_COOLDOWN (seconds) tune it.
func sessionConfig() hook.Session {
	home, _ := os.UserHomeDir()
	n := func(k string) int {
		v, _ := strconv.Atoi(os.Getenv(k))
		return v
	}
	return hook.Session{
		StateDir: stateDefault(),
		Home:     home,
		Min:      n("QM_CHECKPOINT_MIN"),
		Any:      n("QM_CHECKPOINT_ANY"),
		Cooldown: time.Duration(n("QM_CHECKPOINT_COOLDOWN")) * time.Second,
	}
}

// hookEvent logs a hook deny or error, best-effort: a failed write is dropped
// so telemetry can never break a hook. Err is truncated and never carries
// tool input.
func hookEvent(name, verdict, rule, msg string) {
	if len(msg) > 200 {
		msg = msg[:200]
	}
	_ = dlog.Append(dlog.DefaultPath(), dlog.Event{Hook: name, Verdict: verdict, Rule: rule, Err: msg})
}

// editRules returns the rule text for the file being edited, once per
// session per language; "" means inject nothing. A bad rules file returns
// the error so the caller can log it; the hook still fails open.
func editRules(inp hook.Input) (string, error) {
	path := inp.FilePath()
	if path == "" {
		return "", nil
	}
	dir := rules.Dir()
	cfg, err := rules.Load(dir)
	if err != nil {
		return "", err
	}
	lang := cfg.Match(path)
	if lang == "" {
		return "", nil
	}
	text := rules.Text(dir, lang)
	if text == "" || rules.Seen(filepath.Join(stateDefault(), "rules-seen"), inp.SessionID, lang) {
		return "", nil
	}
	return "Rules for " + lang + " files:\n" + text, nil
}

// markers builds the ladder thresholds from the policy; a bad policy
// falls back to defaults so enforcement never silently turns off.
func markers() hook.Markers {
	p := loadPolicy()
	m := hook.Markers{
		Dir:    hook.DefaultMarkerDir(),
		Now:    time.Now(),
		Exempt: p.Ladder.ExemptAgents,
	}
	for _, t := range p.Tiers {
		if !t.Required {
			continue
		}
		w := t.Window.D()
		if w <= 0 {
			w = p.Ladder.Window.D()
		}
		m.Required = append(m.Required, hook.Requirement{Name: t.Name, Window: w, SkipWindow: p.Ladder.SkipWindow.D()})
	}
	return m
}

// loadPolicy returns the user's policy, or the defaults if it is unreadable.
func loadPolicy() policy.Policy {
	p, err := policy.Load(policy.DefaultPath())
	if err != nil {
		return policy.Default()
	}
	return p
}

// statsOptions names the user's tiers for the report; a tier whose backends
// are all class claude counts as Claude spend.
func statsOptions(p policy.Policy) stats.Options {
	class := make(map[string]string, len(p.Backends))
	for _, b := range p.Backends {
		class[b.Name] = b.Class
	}
	o := stats.Options{Baseline: p.Ladder.Baseline, Prices: map[string]stats.Price{}}
	if in, out := p.Ladder.BaselineIn, p.Ladder.BaselineOut; in > 0 || out > 0 {
		o.Baseline = fmt.Sprintf("$%g/$%g per M", in, out)
		o.Prices[o.Baseline] = stats.Price{In: in, Out: out}
	}
	for _, t := range p.Tiers {
		o.Order = append(o.Order, t.Name)
		if t.PriceIn > 0 || t.PriceOut > 0 {
			o.Prices[t.Name] = stats.Price{In: t.PriceIn, Out: t.PriceOut}
		}
		allClaude := len(t.Backends) > 0
		for _, b := range t.Backends {
			if class[b] != "claude" {
				allClaude = false
			}
		}
		if allClaude {
			o.Claude = append(o.Claude, t.Name)
		}
	}
	return o
}

func runPolicy(args []string, in io.Reader, out, errw io.Writer) int {
	if len(args) > 0 && args[0] == "simulate" {
		return runSimulate(args[1:], in, out, errw)
	}
	if len(args) != 1 || args[0] != "check" {
		fmt.Fprintln(errw, "usage: qm policy check | simulate")
		return 2
	}
	path := policy.DefaultPath()
	p, err := policy.Load(path)
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	for _, w := range p.Warnings() {
		fmt.Fprintln(errw, "qm: warning:", w)
	}
	if _, err := os.Stat(path); err != nil {
		fmt.Fprintf(out, "no policy file at %s; defaults are valid\n", path)
		return 0
	}
	fmt.Fprintf(out, "%s: ok\n", path)
	return 0
}
