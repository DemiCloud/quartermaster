// Package inventory lists what a Claude Code config directory loads:
// skills, agents, plugins, MCP servers and hooks. It is read-only.
package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Kinds of inventory item.
const (
	Skill  = "skill"
	Agent  = "agent"
	Plugin = "plugin"
	MCP    = "mcp"
	Hook   = "hook"
	File   = "file"
)

// Item is one configured thing.
type Item struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"` // file or setting it comes from
	Detail  string `json:"detail,omitempty"`
	Path    string `json:"path,omitempty"` // absolute file backing the item
}

type settings struct {
	EnabledPlugins     map[string]bool            `json:"enabledPlugins"`
	MCPServers         map[string]json.RawMessage `json:"mcpServers"`
	DisabledMCPServers []string                   `json:"disabledMcpServers"`
	Permissions        struct {
		Deny []string `json:"deny"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// Scan inventories the user-level config in dir (normally ~/.claude).
// Missing files and directories are not errors.
func Scan(dir string) ([]Item, error) {
	var s settings
	sp := filepath.Join(dir, "settings.json")
	b, err := os.ReadFile(sp)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	denied := map[string]bool{}
	for _, d := range s.Permissions.Deny {
		denied[d] = true
	}
	off := map[string]bool{}
	for _, n := range s.DisabledMCPServers {
		off[n] = true
	}

	var items []Item
	for _, p := range findSkills(filepath.Join(dir, "skills")) {
		items = append(items, Item{Skill, p.name, !denied["Skill("+p.name+")"], p.path, "", filepath.Join(p.path, "SKILL.md")})
	}
	agents, _ := filepath.Glob(filepath.Join(dir, "agents", "*.md"))
	for _, f := range agents {
		n := strings.TrimSuffix(filepath.Base(f), ".md")
		items = append(items, Item{Agent, n, !denied["Agent("+n+")"], f, "", f})
	}
	for n, on := range s.EnabledPlugins {
		items = append(items, Item{Plugin, n, on, sp, "", sp})
	}
	for n := range s.MCPServers {
		items = append(items, Item{MCP, n, !off[n], sp, "", sp})
	}
	for ev, groups := range s.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				items = append(items, Item{Hook, ev, true, sp, strings.TrimSpace(g.Matcher + " " + h.Command), sp})
			}
		}
	}
	items = append(items, findFiles(dir)...)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].Detail < items[j].Detail
	})
	return items, nil
}

type skillRef struct{ name, path string }

// findSkills returns directories holding SKILL.md, looking up to three levels
// deep so grouped folders (for example synced/) are found.
func findSkills(root string) []skillRef {
	var out []skillRef
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			if !e.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err == nil {
				out = append(out, skillRef{e.Name(), p})
			} else if depth < 3 {
				walk(p, depth+1)
			}
		}
	}
	walk(root, 1)
	return out
}

// MaxFileSize caps ReadFile.
const MaxFileSize = 1 << 20

// findFiles lists Claude config files in dir: the well-known top-level files
// plus *.md under rules/ and commands/ (up to three levels deep).
func findFiles(dir string) []Item {
	var out []Item
	add := func(p string) {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return
		}
		out = append(out, Item{File, filepath.ToSlash(rel), true, "user", strconv.FormatInt(fi.Size(), 10), p})
	}
	for _, n := range []string{"CLAUDE.md", "settings.json", "settings.local.json", "keybindings.json"} {
		add(filepath.Join(dir, n))
	}
	for _, sub := range []string{"rules", "commands"} {
		var walk func(d string, depth int)
		walk = func(d string, depth int) {
			ents, err := os.ReadDir(d)
			if err != nil {
				return
			}
			for _, e := range ents {
				p := filepath.Join(d, e.Name())
				switch {
				case e.IsDir():
					if depth < 3 {
						walk(p, depth+1)
					}
				case strings.HasSuffix(e.Name(), ".md"):
					add(p)
				}
			}
		}
		walk(filepath.Join(dir, sub), 1)
	}
	return out
}

// ReadFile returns the contents of path, which must resolve (after cleaning
// and symlink evaluation) to a regular file inside dir and be at most
// MaxFileSize bytes.
func ReadFile(dir, path string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if root, err = filepath.Abs(root); err != nil {
		return "", err
	}
	p, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s is outside %s", path, dir)
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	if fi.Size() > MaxFileSize {
		return "", fmt.Errorf("%s is larger than %d bytes", path, MaxFileSize)
	}
	b, err := os.ReadFile(p)
	return string(b), err
}
