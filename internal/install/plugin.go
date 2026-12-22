package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
)

// SetPlugin sets enabledPlugins[name] in settingsPath, touching nothing else.
// The previous file is copied to stateDir/backups first. The plugin must
// already be listed: qm never invents plugin entries.
func SetPlugin(settingsPath, stateDir, name string, on bool, now time.Time) error {
	orig, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	root, err := parseSettings(settingsPath)
	if err != nil {
		return err
	}
	ep := root.Get("enabledPlugins")
	if ep == nil || ep.Kind != Object {
		return errors.New(`settings has no "enabledPlugins" object`)
	}
	if ep.Get(name) == nil {
		return fmt.Errorf("plugin %q is not in enabledPlugins", name)
	}
	val := "false"
	if on {
		val = "true"
	}
	ep.Set(name, &Node{Kind: Scalar, Raw: val})
	backup := filepath.Join(stateDir, "backups", "settings-"+now.UTC().Format("20060102T150405Z")+".json")
	if err := demibase.WriteFile(backup, orig, 0o600); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(settingsPath); err == nil {
		mode = fi.Mode().Perm()
	}
	return demibase.WriteFile(settingsPath, append(root.Marshal(), '\n'), mode)
}
