// Package inventory lists what a Claude Code config directory loads:
// skills, agents, plugins, MCP servers and hooks. It is read-only.
package inventory

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Kinds of inventory item.
const (
	Skill  = "skill"
	Agent  = "agent"
	Plugin = "plugin"
	MCP    = "mcp"
	Hook   = "hook"
)

// Item is one configured thing.
type Item struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"` // file or setting it comes from
	Detail  string `json:"detail,omitempty"`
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
		items = append(items, Item{Skill, p.name, !denied["Skill("+p.name+")"], p.path, ""})
	}
	agents, _ := filepath.Glob(filepath.Join(dir, "agents", "*.md"))
	for _, f := range agents {
		n := strings.TrimSuffix(filepath.Base(f), ".md")
		items = append(items, Item{Agent, n, !denied["Agent("+n+")"], f, ""})
	}
	for n, on := range s.EnabledPlugins {
		items = append(items, Item{Plugin, n, on, sp, ""})
	}
	for n := range s.MCPServers {
		items = append(items, Item{MCP, n, !off[n], sp, ""})
	}
	for ev, groups := range s.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				items = append(items, Item{Hook, ev, true, sp, strings.TrimSpace(g.Matcher + " " + h.Command)})
			}
		}
	}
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
