package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/backend"
	"github.com/demicloud/quartermaster/internal/cred"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/hook"
	"github.com/demicloud/quartermaster/internal/policy"
	"github.com/demicloud/quartermaster/internal/sanitize"
	"github.com/demicloud/quartermaster/internal/secrets"
	"github.com/demicloud/quartermaster/internal/slot"
)

const (
	exitNoBackend = 3 // nothing eligible or every attempt failed: escalate

	slotPoll = 200 * time.Millisecond // how often a queued job looks for a free slot
)

// dispatcher walks the policy's tiers in file order and calls the first
// backend that answers. It records every attempt and touches the tier's
// ladder marker, so a real try satisfies the hook.
type dispatcher struct {
	pol       policy.Policy
	store     cred.Store
	client    backend.Client
	logPath   string
	markerDir string
	now       func() time.Time
}

type delegateOpts struct {
	Tier    string // restrict to one tier; empty means all, in order
	Private bool   // input is private: skip public_only backends
	Class   string // caller-declared task class, logged with the run
	Sup     string // caller-declared supervisor model, logged with the run
}

// order returns the tier's backends: file order, or fewest calls today first
// for the least-used-today and least-busy spreads (the latter breaks ties so).
func (d dispatcher) order(t policy.Tier, ev []dlog.Event) []string {
	names := append([]string(nil), t.Backends...)
	if t.Spread != "least-used-today" && t.Spread != "least-busy" {
		return names
	}
	day := d.now().Truncate(24 * time.Hour).Unix()
	used := map[string]int{}
	for _, e := range ev {
		if e.Tier == t.Name && e.TS >= day && e.Skipped == "" && !e.Escalated && e.Outcome == "" {
			used[e.Agent]++
		}
	}
	sort.SliceStable(names, func(i, j int) bool { return used[names[i]] < used[names[j]] })
	return names
}

func (d dispatcher) run(ctx context.Context, prompt string, o delegateOpts, errw io.Writer) (string, error) {
	text, _, err := d.exec(ctx, prompt, o, errw)
	return text, err
}

// newID returns a short random delegation id.
func newID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b)
}

// skip records that a backend was passed over, and why.
func (d dispatcher) skip(id, tier, agent, reason string) {
	_ = dlog.Append(d.logPath, dlog.Event{TS: d.now().Unix(), Tier: tier, Agent: agent, Skipped: reason, ID: id})
}

// exec is run plus the delegation id every logged event of this run carries.
func (d dispatcher) exec(ctx context.Context, prompt string, o delegateOpts, errw io.Writer) (string, string, error) {
	if o.Tier != "" {
		found := false
		for _, t := range d.pol.Tiers {
			found = found || t.Name == o.Tier
		}
		if !found {
			return "", "", fmt.Errorf("no tier %q in policy", o.Tier)
		}
	}
	if !dlog.ValidClass(o.Class) {
		return "", "", fmt.Errorf("invalid class %q: use up to 24 of a-z 0-9 - _", o.Class)
	}
	if !dlog.ValidSup(o.Sup) {
		return "", "", fmt.Errorf("invalid sup %q: use up to 24 of a-z 0-9 - _", o.Sup)
	}
	id := newID()
	last := o.Tier // the tier the ladder was last in: where the work escalates from
	byName := make(map[string]policy.Backend, len(d.pol.Backends))
	for _, b := range d.pol.Backends {
		byName[b.Name] = b
	}
	ev, _ := dlog.ReadAll(d.logPath)
	found := secrets.Scan(prompt)
	if len(found) > 0 {
		fmt.Fprintf(errw, "qm: prompt looks like it contains secrets (%s): only loopback backends will see it\n", strings.Join(found, ", "))
	}
	for _, t := range d.pol.Tiers {
		if o.Tier != "" && t.Name != o.Tier {
			continue
		}
		last = t.Name
		var ready []policy.Backend
		for _, name := range d.order(t, ev) {
			b := byName[name]
			switch {
			case !backend.Supported(b.Class):
				d.skip(id, t.Name, b.Name, "unsupported")
			case o.Private && b.PublicOnly:
				d.skip(id, t.Name, b.Name, "public_only")
			case len(found) > 0 && !policy.IsLoopback(b.URL):
				d.skip(id, t.Name, b.Name, "secret")
			default:
				ready = append(ready, b)
			}
		}
		for len(ready) > 0 {
			i, release, err := d.acquire(ctx, ready, t.Spread == "least-busy")
			if err != nil {
				return "", id, err
			}
			b := ready[i]
			ready = slices.Delete(ready, i, i+1)
			text, err := d.try(ctx, id, o.Class, o.Sup, t.Name, b, prompt)
			release()
			if err != nil {
				fmt.Fprintf(errw, "qm: %s/%s: %s\n", t.Name, b.Name, sanitize.Text(err.Error()))
				continue
			}
			return text, id, nil
		}
	}
	cwd, _ := os.Getwd()
	_ = dlog.Append(d.logPath, dlog.Event{TS: d.now().Unix(), Tier: last, CWD: filepath.Base(cwd), Escalated: true, ID: id, Class: o.Class, Sup: o.Sup})
	return "", id, errors.New("no eligible backend answered")
}

// acquire waits until one of the backends has a free job slot and takes it.
// Slots live beside the log, so every qm process of the user shares them.
func (d dispatcher) acquire(ctx context.Context, bs []policy.Backend, leastBusy bool) (int, func(), error) {
	cands := make([]slot.Candidate, len(bs))
	for i, b := range bs {
		cands[i] = slot.Candidate{Name: b.Name, Max: b.MaxJobs}
	}
	dir := filepath.Join(filepath.Dir(d.logPath), "slots")
	for {
		if err := ctx.Err(); err != nil {
			return -1, nil, err
		}
		i, release, err := slot.Pick(dir, cands, leastBusy)
		if err != nil || i >= 0 {
			return i, release, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(slotPoll):
		}
	}
}

func (d dispatcher) try(ctx context.Context, id, class, sup, tier string, b policy.Backend, prompt string) (string, error) {
	// Touch the marker first: a failed or rate-limited try still counts.
	_ = os.MkdirAll(d.markerDir, 0o755)
	_ = os.WriteFile(filepath.Join(d.markerDir, tier), nil, 0o644)

	spec := backend.Spec{Class: b.Class, URL: b.URL, Model: b.Model}
	var secrets []string
	for _, f := range []struct {
		ref string
		dst *string
	}{{b.Credential, &spec.Key}, {b.Account, &spec.Account}} {
		if f.ref == "" {
			continue
		}
		v, err := d.store.Resolve(f.ref)
		if err != nil {
			d.skip(id, tier, b.Name, "credential")
			return "", err
		}
		*f.dst = v
		secrets = append(secrets, v)
	}
	cwd, _ := os.Getwd()
	ev := dlog.Event{Tier: tier, Agent: b.Name, Model: b.Model, CWD: filepath.Base(cwd), ID: id, Class: class, Sup: sup}
	res, err := d.client.Chat(ctx, spec, prompt)
	if err != nil {
		no := false
		ev.OK = &no
		_ = dlog.Append(d.logPath, ev)
		return "", errors.New(cred.Redact(err.Error(), secrets...))
	}
	ev.Tin, ev.Tout, ev.Secs = res.Tin, res.Tout, res.Secs
	_ = dlog.Append(d.logPath, ev)
	return sanitize.Text(res.Text), nil
}

// defaultDispatcher loads the user's policy and wires the real stores.
func defaultDispatcher() (dispatcher, error) {
	p, err := policy.Load(policy.DefaultPath())
	if err != nil {
		return dispatcher{}, err
	}
	return dispatcher{
		pol:       p,
		store:     cred.Store{Path: cred.DefaultPath(), Keyring: true},
		logPath:   dlog.DefaultPath(),
		markerDir: hook.DefaultMarkerDir(),
		now:       time.Now,
	}, nil
}

// parseDelegateArgs parses `qm delegate` flags. Input is private unless --public is given.
func parseDelegateArgs(args []string, errw io.Writer) (delegateOpts, error) {
	fs := pflag.NewFlagSet("delegate", pflag.ContinueOnError)
	fs.SetOutput(errw)
	tier := fs.StringP("tier", "t", "", "only this tier")
	public := fs.Bool("public", false, "input is not private: allow public-only backends")
	class := fs.String("class", "", "task class to log (read, code-small, ...)")
	sup := fs.String("sup", "", "supervisor model issuing this (opus, sonnet, ...)")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm delegate - run a prompt (stdin) down the tier ladder")
		fmt.Fprintln(errw, "usage: qm delegate [-t TIER] [--public] [--class NAME] [--sup MODEL]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return delegateOpts{}, err
	}
	return delegateOpts{Tier: *tier, Private: !*public, Class: *class, Sup: *sup}, nil
}

func runDelegate(args []string, in io.Reader, out, errw io.Writer) int {
	opts, err := parseDelegateArgs(args, errw)
	if err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	prompt, err := io.ReadAll(in)
	if err != nil || len(prompt) == 0 {
		fmt.Fprintln(errw, "qm: no prompt on stdin")
		return 2
	}
	d, err := defaultDispatcher()
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	text, id, err := d.exec(context.Background(), string(prompt), opts, errw)
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return exitNoBackend
	}
	fmt.Fprintln(errw, "qm: delegation", id)
	fmt.Fprintln(out, text)
	return 0
}
