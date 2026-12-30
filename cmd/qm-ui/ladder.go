package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
	"github.com/demicloud/quartermaster/internal/policy"
)

// ladderDoc is an editable copy of ladder.toml. Edits change P only; save
// writes the file.
type ladderDoc struct {
	Path  string
	P     policy.Policy
	Dirty bool
	orig  []byte // file content as loaded; nil when there was no file
}

// loadLadder reads the ladder at path; a missing file gives the defaults.
func loadLadder(path string) (*ladderDoc, error) {
	orig, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &ladderDoc{Path: path, P: policy.Default()}, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := policy.Parse(bytes.NewReader(bytes.TrimPrefix(orig, []byte("\xef\xbb\xbf"))))
	if err != nil {
		return nil, err
	}
	return &ladderDoc{Path: path, P: p, orig: orig}, nil
}

// headerComments is the comment block at the top of a ladder file.
func headerComments(b []byte) string {
	var out strings.Builder
	for _, line := range strings.SplitAfter(string(b), "\n") {
		t := strings.TrimSpace(line)
		if t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		out.WriteString(line)
	}
	return out.String()
}

// save validates the draft, backs up the old file under stateDir and writes
// the new one. It refuses if the file changed since it was loaded. The header
// comment block is kept; other comments are lost (they remain in the backup).
func (d *ladderDoc) save(stateDir string, now time.Time) error {
	body, err := policy.Marshal(d.P)
	if err != nil {
		return err
	}
	out := append([]byte(headerComments(d.orig)), body...)
	if err := writeChecked(d.Path, d.orig, out, stateDir, now); err != nil {
		return err
	}
	d.orig, d.Dirty = out, false
	return nil
}

// writeChecked replaces path with data, after checking that the file still
// holds orig (nil: still absent) and copying it to stateDir/backups.
func writeChecked(path string, orig, data []byte, stateDir string, now time.Time) error {
	mode := fs.FileMode(0o600)
	cur, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if orig != nil {
			return fmt.Errorf("%s was removed since it was opened", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if orig == nil || !bytes.Equal(cur, orig) {
			return fmt.Errorf("%s changed on disk since it was opened; reload first", path)
		}
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = fi.Mode().Perm()
		dir := filepath.Join(stateDir, "backups")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		name := now.Format("20060102-150405.000") + "-" + filepath.Base(path)
		if err := os.WriteFile(filepath.Join(dir, name), cur, 0o600); err != nil {
			return err
		}
	}
	return demibase.WriteFile(path, data, mode)
}

func (d *ladderDoc) tierIndex(name string) int {
	return slices.IndexFunc(d.P.Tiers, func(t policy.Tier) bool { return t.Name == name })
}

func (d *ladderDoc) backendIndex(name string) int {
	return slices.IndexFunc(d.P.Backends, func(b policy.Backend) bool { return b.Name == name })
}

func checkTierName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return errors.New("a tier name must be non-empty and contain no / or \\")
	}
	return nil
}

// addTier appends an empty tier; it needs an endpoint before it can be saved.
func (d *ladderDoc) addTier(name string) error {
	name = strings.TrimSpace(name)
	if err := checkTierName(name); err != nil {
		return err
	}
	if d.tierIndex(name) >= 0 {
		return fmt.Errorf("there is already a tier named %q", name)
	}
	d.P.Tiers = append(d.P.Tiers, policy.Tier{Name: name})
	d.Dirty = true
	return nil
}

func (d *ladderDoc) renameTier(i int, name string) error {
	name = strings.TrimSpace(name)
	old := d.P.Tiers[i].Name
	if name == old {
		return nil
	}
	if err := checkTierName(name); err != nil {
		return err
	}
	if d.tierIndex(name) >= 0 {
		return fmt.Errorf("there is already a tier named %q", name)
	}
	d.P.Tiers[i].Name = name
	if d.P.Ladder.Baseline == old {
		d.P.Ladder.Baseline = name
	}
	d.Dirty = true
	return nil
}

func (d *ladderDoc) removeTier(i int) {
	if d.P.Ladder.Baseline == d.P.Tiers[i].Name {
		d.P.Ladder.Baseline = ""
	}
	d.P.Tiers = slices.Delete(d.P.Tiers, i, i+1)
	d.Dirty = true
}

// move takes s[from] out and puts it back at index to, in place; it reports
// whether anything moved.
func move[T any](s []T, from, to int) bool {
	if from < 0 || from >= len(s) || to < 0 || to >= len(s) || from == to {
		return false
	}
	v := s[from]
	if from < to {
		copy(s[from:], s[from+1:to+1])
	} else {
		copy(s[to+1:], s[to:from])
	}
	s[to] = v
	return true
}

func (d *ladderDoc) moveTier(from, to int) {
	d.Dirty = move(d.P.Tiers, from, to) || d.Dirty
}

func (d *ladderDoc) moveBackend(tier, from, to int) {
	d.Dirty = move(d.P.Tiers[tier].Backends, from, to) || d.Dirty
}

// assign adds an endpoint to the end of a tier; unassign removes it.
func (d *ladderDoc) assign(tier int, backend string) {
	t := &d.P.Tiers[tier]
	if !slices.Contains(t.Backends, backend) {
		t.Backends = append(t.Backends, backend)
		d.Dirty = true
	}
}

func (d *ladderDoc) unassign(tier int, backend string) {
	t := &d.P.Tiers[tier]
	if i := slices.Index(t.Backends, backend); i >= 0 {
		t.Backends = slices.Delete(t.Backends, i, i+1)
		d.Dirty = true
	}
}

// putBackend adds b (i < 0) or replaces endpoint i, following a rename into
// the tiers that use it.
func (d *ladderDoc) putBackend(i int, b policy.Backend) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return errors.New("an endpoint needs a name")
	}
	if j := d.backendIndex(b.Name); j >= 0 && j != i {
		return fmt.Errorf("there is already an endpoint named %q", b.Name)
	}
	probe := policy.Default()
	probe.Backends, probe.Tiers = []policy.Backend{b}, nil
	if err := probe.Validate(); err != nil {
		_, msg, _ := strings.Cut(err.Error(), "): ")
		return errors.New(msg)
	}
	old := b.Name
	if i < 0 {
		d.P.Backends = append(d.P.Backends, b)
	} else {
		old = d.P.Backends[i].Name
		d.P.Backends[i] = b
	}
	for t := range d.P.Tiers {
		if k := slices.Index(d.P.Tiers[t].Backends, old); k >= 0 {
			d.P.Tiers[t].Backends[k] = b.Name
		}
	}
	d.Dirty = true
	return nil
}

func (d *ladderDoc) removeBackend(i int) {
	name := d.P.Backends[i].Name
	for t := range d.P.Tiers {
		d.unassign(t, name)
	}
	d.P.Backends = slices.Delete(d.P.Backends, i, i+1)
	d.Dirty = true
}

// usedBy names the tiers that include an endpoint.
func (d *ladderDoc) usedBy(backend string) []string {
	var out []string
	for _, t := range d.P.Tiers {
		if slices.Contains(t.Backends, backend) {
			out = append(out, t.Name)
		}
	}
	return out
}
