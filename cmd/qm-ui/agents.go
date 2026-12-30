package main

// Claude Code agents generated from the ladder: one per Claude endpoint, so an
// Agent call can name an exact model. Their descriptions give the order.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/demicloud/quartermaster/internal/policy"
)

// agentManifest, in the state dir, maps each file qm wrote to its hash.
const agentManifest = "claude-agents.json"

var (
	agentSlug  = regexp.MustCompile(`[^a-z0-9]+`)
	agentModel = regexp.MustCompile(`^[A-Za-z0-9._\[\]-]+$`)
	agentFile  = regexp.MustCompile(`^qm-[a-z0-9-]+\.md$`)
)

// agentFiles renders one agent per Claude endpoint of the tiers, by file name,
// in ladder order.
func agentFiles(p policy.Policy) (map[string][]byte, error) {
	type rung struct{ name, model string }
	var rungs []rung
	seen := map[string]bool{}
	for _, t := range p.Tiers {
		for _, n := range t.Backends {
			i := slices.IndexFunc(p.Backends, func(b policy.Backend) bool { return b.Name == n })
			if i < 0 || p.Backends[i].Class != "claude" {
				continue
			}
			name := "qm-" + strings.Trim(agentSlug.ReplaceAllString(strings.ToLower(n), "-"), "-")
			model := p.Backends[i].Model
			if !agentModel.MatchString(model) {
				return nil, fmt.Errorf("endpoint %q: %q is not a model name", n, model)
			}
			if seen[name] || !agentFile.MatchString(name+".md") {
				return nil, fmt.Errorf("endpoint %q: rename it, its agent needs a distinct name in a-z and 0-9", n)
			}
			seen[name] = true
			rungs = append(rungs, rung{name, model})
		}
	}
	files := map[string][]byte{}
	for i, r := range rungs {
		use := "Use first for delegated work."
		if i > 0 {
			use = "Use only after " + rungs[i-1].name + " failed or cannot do the task."
		}
		files[r.name+".md"] = fmt.Appendf(nil, `---
name: %s
description: "Rung %d of %d of the qm ladder (%s). %s"
model: %s
---

Do the task you are given. Report what you changed or found. If you could not
do it, say so plainly, so it can go to the next rung.
`, r.name, i+1, len(rungs), r.model, use, r.model)
	}
	return files, nil
}

// agentPlan is what a sync of the agents folder would do.
type agentPlan struct {
	dir, manifest string
	write         map[string][]byte
	remove        []string
	kept          []string          // not written by qm, or edited since
	hashes        map[string]string // the manifest afterwards
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// planAgents compares the wanted files with dir; no wanted files removes what
// qm wrote. A file qm did not write, or one edited since, is left alone.
func planAgents(dir, stateDir string, want map[string][]byte) (agentPlan, error) {
	p := agentPlan{dir: dir, manifest: filepath.Join(stateDir, agentManifest),
		write: map[string][]byte{}, hashes: map[string]string{}}
	old := map[string]string{}
	switch b, err := readFile(p.manifest); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return p, err
	default:
		if err := json.Unmarshal(b, &old); err != nil {
			return p, fmt.Errorf("%s: %w", p.manifest, err)
		}
	}
	names := slices.Collect(maps.Keys(want))
	for n := range old {
		if _, ok := want[n]; !ok && agentFile.MatchString(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		cur, err := readFile(filepath.Join(dir, n))
		absent := errors.Is(err, fs.ErrNotExist)
		if err != nil && !absent {
			return p, err
		}
		data, wanted := want[n]
		ours := !absent && old[n] == hashOf(cur)
		switch {
		case wanted && (absent || ours && !bytes.Equal(cur, data)):
			p.write[n], p.hashes[n] = data, hashOf(data)
		case wanted && ours:
			p.hashes[n] = old[n]
		case !wanted && ours:
			p.remove = append(p.remove, n)
		case !absent:
			p.kept = append(p.kept, n)
			if h, ok := old[n]; ok {
				p.hashes[n] = h
			}
		}
	}
	return p, nil
}

func (p agentPlan) empty() bool { return len(p.write) == 0 && len(p.remove) == 0 }

func (p agentPlan) String() string {
	var b strings.Builder
	line := func(label string, names []string) {
		if len(names) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", label, strings.Join(names, ", "))
		}
	}
	line("Write", slices.Sorted(maps.Keys(p.write)))
	line("Remove", p.remove)
	line("Left alone (not written by qm, or edited)", p.kept)
	return b.String()
}

// apply carries the plan out. The manifest is written first, so that a partial
// failure leaves no file qm cannot recognise.
func (p agentPlan) apply() error {
	save := func() error {
		b, err := json.MarshalIndent(p.hashes, "", "  ")
		if err != nil {
			return err
		}
		return writeFile(p.manifest, b, 0o600)
	}
	// Removed files stay listed until they are gone.
	final := maps.Clone(p.hashes)
	for _, n := range p.remove {
		cur, err := readFile(filepath.Join(p.dir, n))
		if err != nil {
			return err
		}
		p.hashes[n] = hashOf(cur)
	}
	if err := save(); err != nil {
		return err
	}
	for n, data := range p.write {
		if err := writeFile(filepath.Join(p.dir, n), data, 0o644); err != nil {
			return err
		}
	}
	for _, n := range p.remove {
		if err := os.Remove(filepath.Join(p.dir, n)); err != nil {
			return err
		}
	}
	p.hashes = final
	return save()
}

// confirmAgents previews writing or removing the Claude agents on the target,
// then does it if the user confirms.
func (w *window) confirmAgents(install bool) {
	title, label := "Remove Claude agents", "Remove"
	var want map[string][]byte
	if install {
		title, label = "Install Claude agents", "Install"
		if w.doc == nil || w.doc.Dirty {
			w.app.Alert(title, "The ladder is not saved.")
			return
		}
		var err error
		if want, err = agentFiles(w.doc.P); err != nil {
			w.app.Alert(title, err.Error())
			return
		}
	}
	dir := filepath.Join(w.tgt.Claude, "agents")
	plan, err := planAgents(dir, w.tgt.State, want)
	if err != nil {
		w.errMsg = err.Error()
		return
	}
	if plan.empty() {
		msg := "Nothing to change.\n" + plan.String()
		w.app.Alert(title, msg)
		return
	}
	w.app.Confirm(title, "In "+dir+":\n\n"+plan.String()+"\nNew Claude Code sessions see the change.", label, func() {
		if err := plan.apply(); err != nil {
			w.errMsg = err.Error()
		}
		w.changed()
	})
}
