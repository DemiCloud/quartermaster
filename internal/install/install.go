// Package install adds qm hooks to a Claude Code settings.json and removes
// exactly what it added. Everything it does is recorded in a manifest.
package install

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Op is one hook to install. Replaces, if set, names a legacy hook command in
// the same event and matcher that qm takes over (restored on uninstall).
type Op struct {
	Event, Matcher, Command, Replaces string
}

// Entry records one installed hook.
type Entry struct {
	Event        string  `json:"event"`
	Matcher      string  `json:"matcher"`
	Command      string  `json:"command"`
	Hash         string  `json:"hash"`            // of the hook object as installed
	Prior        *string `json:"prior,omitempty"` // hook object that was replaced
	Index        int     `json:"index"`           // position within the group's hooks
	CreatedGroup bool    `json:"created_group,omitempty"`
	CreatedEvent bool    `json:"created_event,omitempty"`
}

// Manifest is what qm knows about its own changes.
type Manifest struct {
	Version      int     `json:"version"`
	SettingsPath string  `json:"settings_path"`
	Backup       string  `json:"backup"`
	InstalledAt  string  `json:"installed_at"`
	Entries      []Entry `json:"entries"`
}

// Result describes what an operation did (or would do, for a dry run).
type Result struct {
	Changes []string
	Notes   []string
	New     []byte // resulting settings.json
}

// ManifestPath is where the manifest lives under stateDir.
func ManifestPath(stateDir string) string { return filepath.Join(stateDir, "install.json") }

// LoadManifest reads the manifest; a missing file returns (nil, nil).
func LoadManifest(stateDir string) (*Manifest, error) {
	b, err := os.ReadFile(ManifestPath(stateDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest %s: %w", ManifestPath(stateDir), err)
	}
	return &m, nil
}

func hookNode(cmd string) *Node {
	h := NewObject()
	h.Set("type", NewString("command"))
	h.Set("command", NewString(cmd))
	return h
}

func hashNode(n *Node) string {
	s := sha256.Sum256(n.Marshal())
	return hex.EncodeToString(s[:])
}

func matcherIs(g *Node, matcher string) bool {
	m := g.Get("matcher")
	if m == nil {
		return matcher == ""
	}
	return m.Raw == NewString(matcher).Raw
}

func findGroup(groups *Node, matcher string) *Node {
	for _, g := range groups.Items {
		if g.Kind == Object && matcherIs(g, matcher) {
			return g
		}
	}
	return nil
}

func hookCommand(h *Node) string {
	c := h.Get("command")
	if c == nil {
		return ""
	}
	var s string
	if json.Unmarshal([]byte(c.Raw), &s) != nil {
		return ""
	}
	return s
}

func indexOfCommand(hooks *Node, cmd string) int {
	for i, h := range hooks.Items {
		if h.Kind == Object && hookCommand(h) == cmd {
			return i
		}
	}
	return -1
}

func parseSettings(path string) (*Node, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	root, err := ParseNode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if root.Kind != Object {
		return nil, fmt.Errorf("%s: not a JSON object", path)
	}
	return root, nil
}

// Install applies ops to settingsPath. With dry set it writes nothing.
func Install(settingsPath, stateDir string, ops []Op, now time.Time, dry bool) (*Result, error) {
	if m, err := LoadManifest(stateDir); err != nil {
		return nil, err
	} else if m != nil {
		return nil, errors.New("already installed; run uninstall first")
	}
	orig, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil, err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return nil, err
	}
	hooks := root.Get("hooks")
	if hooks == nil {
		hooks = NewObject()
		root.Set("hooks", hooks)
	}
	if hooks.Kind != Object {
		return nil, errors.New(`settings "hooks" is not an object`)
	}
	m := &Manifest{Version: 1, SettingsPath: settingsPath, InstalledAt: now.UTC().Format(time.RFC3339)}
	res := &Result{}
	for _, op := range ops {
		e := Entry{Event: op.Event, Matcher: op.Matcher, Command: op.Command}
		groups := hooks.Get(op.Event)
		if groups == nil {
			groups = NewArray()
			hooks.Set(op.Event, groups)
			e.CreatedEvent = true
		}
		g := findGroup(groups, op.Matcher)
		if g == nil {
			g = NewObject()
			if op.Matcher != "" {
				g.Set("matcher", NewString(op.Matcher))
			}
			g.Set("hooks", NewArray())
			groups.Items = append(groups.Items, g)
			e.CreatedGroup = true
		}
		hl := g.Get("hooks")
		if hl == nil || hl.Kind != Array {
			return nil, fmt.Errorf("%s/%q: group has no hooks array", op.Event, op.Matcher)
		}
		if indexOfCommand(hl, op.Command) >= 0 {
			return nil, fmt.Errorf("%s/%q: %s is already present and not owned by qm", op.Event, op.Matcher, op.Command)
		}
		h := hookNode(op.Command)
		if i := indexOfCommand(hl, op.Replaces); op.Replaces != "" && i >= 0 {
			p := string(hl.Items[i].Marshal())
			e.Prior, e.Index = &p, i
			hl.Items[i] = h
			res.Changes = append(res.Changes, fmt.Sprintf("replace %s with %s (%s %q)", op.Replaces, op.Command, op.Event, op.Matcher))
		} else {
			e.Index = len(hl.Items)
			hl.Items = append(hl.Items, h)
			res.Changes = append(res.Changes, fmt.Sprintf("add %s (%s %q)", op.Command, op.Event, op.Matcher))
			if op.Replaces != "" {
				res.Notes = append(res.Notes, fmt.Sprintf("legacy hook %s not found; added without replacing", op.Replaces))
			}
		}
		e.Hash = hashNode(h)
		m.Entries = append(m.Entries, e)
	}
	res.New = append(root.Marshal(), '\n')
	if dry {
		return res, nil
	}
	m.Backup = filepath.Join(stateDir, "backups", "settings-"+now.UTC().Format("20060102T150405Z")+".json")
	if err := writeAtomic(m.Backup, orig, 0o600); err != nil {
		return nil, err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(settingsPath); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := writeAtomic(settingsPath, res.New, mode); err != nil {
		return nil, err
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := writeAtomic(ManifestPath(stateDir), append(mb, '\n'), 0o600); err != nil {
		return nil, fmt.Errorf("settings changed but manifest not written (backup %s): %w", m.Backup, err)
	}
	return res, nil
}

// Uninstall removes only what the manifest says qm installed and that is
// still byte-for-byte as installed. Anything the user changed is left alone.
func Uninstall(settingsPath, stateDir string, dry bool) (*Result, error) {
	m, err := LoadManifest(stateDir)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("not installed (no manifest)")
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return nil, err
	}
	res := &Result{}
	hooks := root.Get("hooks")
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := m.Entries[i]
		var groups, g, hl *Node
		if hooks != nil {
			groups = hooks.Get(e.Event)
		}
		if groups != nil {
			g = findGroup(groups, e.Matcher)
		}
		if g != nil {
			hl = g.Get("hooks")
		}
		idx := -1
		if hl != nil {
			idx = indexOfCommand(hl, e.Command)
		}
		if idx < 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("%s is already gone (%s %q)", e.Command, e.Event, e.Matcher))
			continue
		}
		if hashNode(hl.Items[idx]) != e.Hash {
			res.Notes = append(res.Notes, fmt.Sprintf("%s was modified since install; left in place (%s %q)", e.Command, e.Event, e.Matcher))
			continue
		}
		if e.Prior != nil {
			p, err := ParseNode([]byte(*e.Prior))
			if err != nil {
				return nil, fmt.Errorf("manifest prior for %s: %w", e.Command, err)
			}
			hl.Items[idx] = p
			res.Changes = append(res.Changes, fmt.Sprintf("restore %s (%s %q)", hookCommand(p), e.Event, e.Matcher))
		} else {
			hl.Items = append(hl.Items[:idx], hl.Items[idx+1:]...)
			res.Changes = append(res.Changes, fmt.Sprintf("remove %s (%s %q)", e.Command, e.Event, e.Matcher))
		}
		if e.CreatedGroup && len(hl.Items) == 0 {
			for j, x := range groups.Items {
				if x == g {
					groups.Items = append(groups.Items[:j], groups.Items[j+1:]...)
					break
				}
			}
		}
		if e.CreatedEvent && len(groups.Items) == 0 {
			hooks.Delete(e.Event)
		}
	}
	res.New = append(root.Marshal(), '\n')
	if dry {
		return res, nil
	}
	fi, err := os.Stat(settingsPath)
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(settingsPath, res.New, fi.Mode().Perm()); err != nil {
		return nil, err
	}
	if err := os.Remove(ManifestPath(stateDir)); err != nil {
		return nil, err
	}
	return res, nil
}

// Finding is one doctor result.
type Finding struct {
	Entry  Entry
	Status string // ok | modified | missing
}

// Doctor compares the manifest with the current settings file.
func Doctor(settingsPath, stateDir string) ([]Finding, error) {
	m, err := LoadManifest(stateDir)
	if err != nil || m == nil {
		return nil, err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, e := range m.Entries {
		st := "missing"
		if hooks := root.Get("hooks"); hooks != nil {
			if groups := hooks.Get(e.Event); groups != nil {
				if g := findGroup(groups, e.Matcher); g != nil {
					if hl := g.Get("hooks"); hl != nil {
						if i := indexOfCommand(hl, e.Command); i >= 0 {
							st = "modified"
							if hashNode(hl.Items[i]) == e.Hash {
								st = "ok"
							}
						}
					}
				}
			}
		}
		out = append(out, Finding{Entry: e, Status: st})
	}
	return out, nil
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".qm-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
