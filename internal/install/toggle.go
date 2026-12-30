package install

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
)

// ReadFile and WriteFile are how this package reaches files. A caller whose
// settings need other access (a WSL distro seen from Windows) replaces them.
var (
	ReadFile  = os.ReadFile
	WriteFile = demibase.WriteFile
)

// commitSettings backs up orig under stateDir/backups and writes root to
// settingsPath, keeping the file's mode.
func commitSettings(settingsPath, stateDir string, orig []byte, root *Node, now time.Time) error {
	backup := filepath.Join(stateDir, "backups", "settings-"+now.UTC().Format("20060102T150405Z")+".json")
	if err := WriteFile(backup, orig, 0o600); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(settingsPath); err == nil {
		mode = fi.Mode().Perm()
	}
	return WriteFile(settingsPath, append(root.Marshal(), '\n'), mode)
}

// stringList returns the array at root[parent...][key], creating the path when
// create is set. A nil result with nil error means it is absent.
func stringList(root *Node, path []string, create bool) (*Node, error) {
	n := root
	for i, k := range path {
		last := i == len(path)-1
		c := n.Get(k)
		if c == nil {
			if !create {
				return nil, nil
			}
			if last {
				c = NewArray()
			} else {
				c = NewObject()
			}
			n.Set(k, c)
		}
		want := Object
		if last {
			want = Array
		}
		if c.Kind != want {
			return nil, errors.New("settings " + k + " has an unexpected type")
		}
		n = c
	}
	return n, nil
}

// setListed adds or removes value in the string array at path. It reports
// whether the document changed.
func setListed(root *Node, path []string, value string, present bool) (bool, error) {
	arr, err := stringList(root, path, present)
	if err != nil || arr == nil {
		return false, err
	}
	raw := NewString(value).Raw
	idx := -1
	for i, it := range arr.Items {
		if it.Kind == Scalar && it.Raw == raw {
			idx = i
			break
		}
	}
	switch {
	case present && idx < 0:
		arr.Items = append(arr.Items, NewString(value))
	case !present && idx >= 0:
		arr.Items = append(arr.Items[:idx], arr.Items[idx+1:]...)
	default:
		return false, nil
	}
	return true, nil
}

func setListedFile(settingsPath, stateDir string, path []string, value string, present bool, now time.Time) error {
	orig, err := ReadFile(settingsPath)
	if err != nil {
		return err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return err
	}
	changed, err := setListed(root, path, value, present)
	if err != nil || !changed {
		return err
	}
	return commitSettings(settingsPath, stateDir, orig, root, now)
}

// SetSkill enables or disables a skill by removing or adding Skill(name) in
// permissions.deny. It is idempotent and touches nothing else.
func SetSkill(settingsPath, stateDir, name string, on bool, now time.Time) error {
	return setListedFile(settingsPath, stateDir, []string{"permissions", "deny"}, "Skill("+name+")", !on, now)
}

// SetAgent enables or disables an agent by removing or adding Agent(name) in
// permissions.deny. It is idempotent and touches nothing else.
func SetAgent(settingsPath, stateDir, name string, on bool, now time.Time) error {
	return setListedFile(settingsPath, stateDir, []string{"permissions", "deny"}, "Agent("+name+")", !on, now)
}

// SetMCP enables or disables an MCP server by removing or adding name in
// disabledMcpServers. It is idempotent and touches nothing else.
func SetMCP(settingsPath, stateDir, name string, on bool, now time.Time) error {
	return setListedFile(settingsPath, stateDir, []string{"disabledMcpServers"}, name, !on, now)
}
