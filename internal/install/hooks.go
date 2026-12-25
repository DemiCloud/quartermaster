package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
)

// HookRef is one hook that was switched off and parked outside settings.json.
type HookRef struct {
	Event      string `json:"event"`
	Matcher    string `json:"matcher"`
	Command    string `json:"command"`
	DisabledAt string `json:"disabled_at"`
	// Raw is the hook object as it was, so extra fields (timeout, ...) survive.
	Raw string `json:"raw,omitempty"`
}

type stashFile struct {
	Version int       `json:"version"`
	Hooks   []HookRef `json:"hooks"`
}

// DisabledHooksPath is where disabled hooks are parked under stateDir.
func DisabledHooksPath(stateDir string) string { return filepath.Join(stateDir, "disabled-hooks.json") }

// DisabledHooks lists hooks currently disabled by qm. A missing stash is not
// an error.
func DisabledHooks(stateDir string) ([]HookRef, error) {
	b, err := os.ReadFile(DisabledHooksPath(stateDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f stashFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", DisabledHooksPath(stateDir), err)
	}
	return f.Hooks, nil
}

func saveStash(stateDir string, hooks []HookRef) error {
	if hooks == nil {
		hooks = []HookRef{}
	}
	b, _ := json.MarshalIndent(stashFile{Version: 1, Hooks: hooks}, "", "  ")
	return demibase.WriteFile(DisabledHooksPath(stateDir), append(b, '\n'), 0o600)
}

func sameHook(r HookRef, event, matcher, command string) bool {
	return r.Event == event && r.Matcher == matcher && r.Command == command
}

func stashIndex(hooks []HookRef, event, matcher, command string) int {
	for i, r := range hooks {
		if sameHook(r, event, matcher, command) {
			return i
		}
	}
	return -1
}

// DisableHook removes one hook command from settings.json (dropping its group
// and event if they become empty) and parks it in stateDir/disabled-hooks.json.
// Disabling a hook that is already parked is a no-op.
func DisableHook(settingsPath, stateDir, event, matcher, command string, now time.Time) error {
	stash, err := DisabledHooks(stateDir)
	if err != nil {
		return err
	}
	orig, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return err
	}
	var groups, g, hl *Node
	hooks := root.Get("hooks")
	if hooks != nil {
		groups = hooks.Get(event)
	}
	if groups != nil {
		g = findGroup(groups, matcher)
	}
	if g != nil {
		hl = g.Get("hooks")
	}
	idx := -1
	if hl != nil && hl.Kind == Array {
		idx = indexOfCommand(hl, command)
	}
	if idx < 0 {
		if stashIndex(stash, event, matcher, command) >= 0 {
			return nil
		}
		return fmt.Errorf("hook %q not found (%s %q)", command, event, matcher)
	}
	node := hl.Items[idx]
	if stashIndex(stash, event, matcher, command) < 0 {
		stash = append(stash, HookRef{Event: event, Matcher: matcher, Command: command,
			DisabledAt: now.UTC().Format(time.RFC3339), Raw: string(node.Marshal())})
		if err := saveStash(stateDir, stash); err != nil {
			return err
		}
	}
	hl.Items = append(hl.Items[:idx], hl.Items[idx+1:]...)
	if len(hl.Items) == 0 {
		for j, x := range groups.Items {
			if x == g {
				groups.Items = append(groups.Items[:j], groups.Items[j+1:]...)
				break
			}
		}
		if len(groups.Items) == 0 {
			hooks.Delete(event)
		}
	}
	return commitSettings(settingsPath, stateDir, orig, root, now)
}

// EnableHook puts a parked hook back into settings.json (appended to a group
// with the same matcher, else a new group) and removes it from the stash.
func EnableHook(settingsPath, stateDir, event, matcher, command string, now time.Time) error {
	stash, err := DisabledHooks(stateDir)
	if err != nil {
		return err
	}
	si := stashIndex(stash, event, matcher, command)
	if si < 0 {
		return fmt.Errorf("hook %q is not disabled (%s %q)", command, event, matcher)
	}
	orig, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return err
	}
	hooks := root.Get("hooks")
	if hooks == nil {
		hooks = NewObject()
		root.Set("hooks", hooks)
	}
	if hooks.Kind != Object {
		return errors.New(`settings "hooks" is not an object`)
	}
	groups := hooks.Get(event)
	if groups == nil {
		groups = NewArray()
		hooks.Set(event, groups)
	}
	if groups.Kind != Array {
		return fmt.Errorf("settings hooks.%s is not an array", event)
	}
	g := findGroup(groups, matcher)
	if g == nil {
		g = NewObject()
		if matcher != "" {
			g.Set("matcher", NewString(matcher))
		}
		g.Set("hooks", NewArray())
		groups.Items = append(groups.Items, g)
	}
	hl := g.Get("hooks")
	if hl == nil || hl.Kind != Array {
		return fmt.Errorf("%s/%q: group has no hooks array", event, matcher)
	}
	if indexOfCommand(hl, command) < 0 {
		h := hookNode(command)
		if stash[si].Raw != "" {
			if n, err := ParseNode([]byte(stash[si].Raw)); err == nil && n.Kind == Object {
				h = n
			}
		}
		hl.Items = append(hl.Items, h)
		if err := commitSettings(settingsPath, stateDir, orig, root, now); err != nil {
			return err
		}
	}
	return saveStash(stateDir, append(stash[:si:si], stash[si+1:]...))
}
