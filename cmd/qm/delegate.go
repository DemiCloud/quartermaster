package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/backend"
	"github.com/demicloud/quartermaster/internal/cred"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/hook"
	"github.com/demicloud/quartermaster/internal/policy"
)

const (
	exitNoBackend = 3 // nothing eligible or every attempt failed: escalate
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
}

// order returns the tier's backends: file order, or fewest calls today first
// for the least-used-today and round-robin spreads.
func (d dispatcher) order(t policy.Tier, ev []dlog.Event) []string {
	names := append([]string(nil), t.Backends...)
	if t.Spread != "least-used-today" && t.Spread != "round-robin" {
		return names
	}
	day := d.now().Truncate(24 * time.Hour).Unix()
	used := map[string]int{}
	for _, e := range ev {
		if e.Tier == t.Name && e.TS >= day {
			used[e.Agent]++
		}
	}
	sort.SliceStable(names, func(i, j int) bool { return used[names[i]] < used[names[j]] })
	return names
}

func (d dispatcher) run(ctx context.Context, prompt string, o delegateOpts, errw io.Writer) (string, error) {
	if o.Tier != "" {
		found := false
		for _, t := range d.pol.Tiers {
			found = found || t.Name == o.Tier
		}
		if !found {
			return "", fmt.Errorf("no tier %q in policy", o.Tier)
		}
	}
	byName := make(map[string]policy.Backend, len(d.pol.Backends))
	for _, b := range d.pol.Backends {
		byName[b.Name] = b
	}
	ev, _ := dlog.ReadAll(d.logPath)
	for _, t := range d.pol.Tiers {
		if o.Tier != "" && t.Name != o.Tier {
			continue
		}
		for _, name := range d.order(t, ev) {
			b := byName[name]
			if !backend.Supported(b.Class) || (o.Private && b.PublicOnly) {
				continue
			}
			text, err := d.try(ctx, t.Name, b, prompt)
			if err != nil {
				fmt.Fprintf(errw, "qm: %s/%s: %v\n", t.Name, b.Name, err)
				continue
			}
			return text, nil
		}
	}
	cwd, _ := os.Getwd()
	_ = dlog.Append(d.logPath, dlog.Event{TS: d.now().Unix(), Tier: "free-ask", CWD: filepath.Base(cwd), Escalated: true})
	return "", errors.New("no eligible backend answered")
}

func (d dispatcher) try(ctx context.Context, tier string, b policy.Backend, prompt string) (string, error) {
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
			return "", err
		}
		*f.dst = v
		secrets = append(secrets, v)
	}
	cwd, _ := os.Getwd()
	ev := dlog.Event{Tier: tier, Agent: b.Name, Model: b.Model, CWD: filepath.Base(cwd)}
	res, err := d.client.Chat(ctx, spec, prompt)
	if err != nil {
		no := false
		ev.OK = &no
		_ = dlog.Append(d.logPath, ev)
		return "", errors.New(cred.Redact(err.Error(), secrets...))
	}
	ev.Tin, ev.Tout, ev.Secs = res.Tin, res.Tout, res.Secs
	_ = dlog.Append(d.logPath, ev)
	return res.Text, nil
}

// defaultDispatcher loads the user's policy and wires the real stores.
func defaultDispatcher() (dispatcher, error) {
	p, err := policy.Load(policy.DefaultPath())
	if err != nil {
		return dispatcher{}, err
	}
	return dispatcher{
		pol:       p,
		store:     cred.Store{Path: cred.DefaultPath()},
		logPath:   dlog.DefaultPath(),
		markerDir: hook.DefaultMarkerDir(),
		now:       time.Now,
	}, nil
}

func runDelegate(args []string, in io.Reader, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("delegate", pflag.ContinueOnError)
	fs.SetOutput(errw)
	tier := fs.StringP("tier", "t", "", "only this tier")
	private := fs.Bool("private", false, "input is private: skip public-only backends")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm delegate - run a prompt (stdin) down the tier ladder")
		fmt.Fprintln(errw, "usage: qm delegate [-t TIER] [--private]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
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
	text, err := d.run(context.Background(), string(prompt), delegateOpts{Tier: *tier, Private: *private}, errw)
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return exitNoBackend
	}
	fmt.Fprintln(out, text)
	return 0
}
