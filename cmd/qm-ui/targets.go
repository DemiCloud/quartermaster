package main

import (
	"context"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/paths"
	"github.com/demicloud/quartermaster/internal/policy"
	"github.com/demicloud/quartermaster/internal/target"
)

// wslRefresh is how often a WSL target is rescanned: UNC reads are slow, F5 forces one.
const wslRefresh = 30 * time.Second

// localTarget is the machine qm-ui runs on.
func localTarget() target.Target {
	t := target.LocalTarget(claudeDir(), dlog.DefaultPath(), paths.State())
	t.Ladder = policy.DefaultPath()
	return t
}

// prefs are qm-ui's own settings; losing them is harmless.
type prefs struct {
	Target string `json:"target"`
}

func prefsPath() string {
	d, err := demibase.Find("qm-ui")
	if err != nil || d.State == "" {
		return ""
	}
	return d.State + "/prefs.json"
}

func loadPrefs() (p prefs) {
	if path := prefsPath(); path != "" {
		_ = demibase.LoadJSON(path, &p)
	}
	return p
}

func savePrefs(p prefs) {
	if path := prefsPath(); path != "" {
		_ = demibase.SaveJSON(path, p)
	}
}

// discover lists WSL distros off the UI thread, then restores the saved target.
// Off Windows the listing fails and only Local remains.
func (w *window) discover() {
	saved := loadPrefs().Target
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ds, err := target.Distros(ctx)
		if err != nil {
			return
		}
		w.app.Post(func() {
			w.targets = ds
			for _, t := range ds {
				if t.Name == saved {
					w.selectTarget(t)
					return
				}
			}
		})
	}()
}

// selectTarget switches to t, asking first if that would lose ladder edits.
func (w *window) selectTarget(t target.Target) {
	if t.Name == w.tgt.Name || w.doc == nil || !w.doc.Dirty {
		w.connect(t)
		return
	}
	w.app.ConfirmDanger("Discard changes?", "The ladder of "+w.tgt.Name+" has a change that is not saved.", "Discard", func() {
		w.doc.Dirty = false
		w.connect(t)
	})
}

// connect switches to t. Reading a WSL home starts the distro, so it runs off the UI thread.
func (w *window) connect(t target.Target) {
	if t.Kind == target.Local {
		w.setTarget(t)
		return
	}
	w.status = "Connecting to " + t.Name + "..."
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		r, err := target.Resolve(ctx, t)
		w.app.Post(func() {
			w.status = ""
			if err != nil {
				w.errMsg = "cannot reach " + t.Name + ": " + err.Error()
				return
			}
			w.setTarget(r)
		})
	}()
}

func (w *window) setTarget(t target.Target) {
	if t.Name != w.tgt.Name {
		w.doc, w.docErr = nil, "not loaded yet"
	}
	w.tgt = t
	savePrefs(prefs{Target: t.Name})
	w.reloadAsync()
}

// targetMenu is the File > Target submenu: Local first, then one radio item per distro.
func (w *window) targetMenu() []ui.MenuItem {
	items := make([]ui.MenuItem, 0, len(w.targets)+1)
	for _, t := range append([]target.Target{localTarget()}, w.targets...) {
		t := t
		item := ui.MenuItem{Label: t.Name, Radio: true, Checked: t.Name == w.tgt.Name, Do: func() { w.selectTarget(t) }}
		if t.Kind == target.WSL && t.Running {
			item.Dot = ui.RGBA{R: 80, G: 200, B: 120, A: 255}
		}
		items = append(items, item)
	}
	return items
}

// due reports whether the periodic refresh should rescan now.
func (w *window) due(now time.Time) bool {
	return w.tgt.Kind != target.WSL || now.Sub(w.loaded) >= wslRefresh
}
