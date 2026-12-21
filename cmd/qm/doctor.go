package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/policy"
)

// check is one policy/environment doctor result.
type check struct {
	Level string // ok | warn | fail
	Msg   string
}

// policyChecks inspects the loaded policy and the marker directory.
// load is the error from loading the policy file, if any.
func policyChecks(p policy.Policy, load error, markerDir, logPath string, now time.Time) []check {
	var cs []check
	add := func(l, f string, a ...any) { cs = append(cs, check{l, fmt.Sprintf(f, a...)}) }

	if load != nil {
		add("fail", "policy unreadable, defaults in use: %v", load)
	}
	required := 0
	for _, t := range p.Tiers {
		if !t.Required {
			continue
		}
		required++
		fi, err := os.Stat(filepath.Join(markerDir, t.Name))
		if err != nil {
			add("warn", "tier %q is required but has no marker yet", t.Name)
			continue
		}
		add("ok", "tier %q required, marker %s old", t.Name, now.Sub(fi.ModTime()).Round(time.Minute))
	}
	if required == 0 {
		add("fail", "no tier has required = true: the ladder check allows every Agent spawn")
	}
	if _, err := dlog.ReadAll(logPath); err != nil {
		add("warn", "delegation log unreadable: %v", err)
	}
	return cs
}

// printChecks writes cs and returns 1 if any check failed.
func printChecks(out io.Writer, cs []check) int {
	rc := 0
	for _, c := range cs {
		if c.Level == "fail" {
			rc = 1
		}
		fmt.Fprintf(out, "%-8s %s\n", c.Level, c.Msg)
	}
	return rc
}
