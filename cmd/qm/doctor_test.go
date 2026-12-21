package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/demicloud/quartermaster/internal/policy"
)

func TestPolicyChecks(t *testing.T) {
	now := time.Now()
	tier := func(req bool) policy.Policy {
		return policy.Policy{Tiers: []policy.Tier{{Name: "local", Required: req}}}
	}
	cases := []struct {
		name   string
		p      policy.Policy
		load   error
		marker bool
		want   map[string]bool // levels expected present
	}{
		{"none required", tier(false), nil, false, map[string]bool{"fail": true}},
		{"required no marker", tier(true), nil, false, map[string]bool{"warn": true}},
		{"required marker", tier(true), nil, true, map[string]bool{"ok": true}},
		{"load error", tier(true), errors.New("bad"), true, map[string]bool{"fail": true, "ok": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.marker {
				if err := os.WriteFile(filepath.Join(dir, "local"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := map[string]bool{}
			for _, ck := range policyChecks(c.p, c.load, dir, filepath.Join(dir, "log.jsonl"), now) {
				got[ck.Level] = true
			}
			for l := range c.want {
				if !got[l] {
					t.Errorf("missing level %q in %v", l, got)
				}
			}
		})
	}
}
