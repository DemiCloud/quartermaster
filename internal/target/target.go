// Package target describes an environment qm-ui can manage: the local machine or a WSL distro.
package target

import (
	"context"
	"path"
	"strings"

	"github.com/DemiCloud/DemiBase/wsl"
)

// Kind is the type of a target.
type Kind string

const (
	Local Kind = "local"
	WSL   Kind = "wsl"
)

// Target is one manageable environment. Paths are as seen from the running qm-ui.
type Target struct {
	Name    string // display name, also the persisted id
	Kind    Kind
	Distro  string // WSL only
	Running bool   // WSL only
	Claude  string // Claude config dir
	Log     string // delegation log
	State   string // qm state dir
	Ladder  string // ladder.toml
}

// LocalTarget wraps the paths qm-ui resolves for this machine.
func LocalTarget(claude, log, state string) Target {
	return Target{Name: "Local", Kind: Local, Claude: claude, Log: log, State: state}
}

// ForDistro builds a WSL target from a distro and its Linux home, reached over UNC.
func ForDistro(d wsl.Distro, home string) Target {
	unc := func(rel string) string { return wsl.UNC(d.Name, path.Join(home, rel)) }
	return Target{
		Name:    d.Name,
		Kind:    WSL,
		Distro:  d.Name,
		Running: d.Running,
		Claude:  unc(".claude"),
		Log:     unc(".local/share/delegation/log.jsonl"),
		State:   unc(".local/state/quartermaster"),
		Ladder:  unc(".config/quartermaster/ladder.toml"),
	}
}

// Skip reports distros that are not user environments (Docker Desktop internals).
func Skip(name string) bool { return strings.HasPrefix(name, "docker-desktop") }

// Distros lists WSL targets without home paths; call Resolve before use. It lists and does not start distros.
func Distros(ctx context.Context) ([]Target, error) {
	ds, err := wsl.Distros(ctx)
	if err != nil {
		return nil, err
	}
	return filter(ds), nil
}

func filter(ds []wsl.Distro) []Target {
	var out []Target
	for _, d := range ds {
		if Skip(d.Name) {
			continue
		}
		out = append(out, Target{Name: d.Name, Kind: WSL, Distro: d.Name, Running: d.Running})
	}
	return out
}

// Resolve fills a WSL target's paths. It starts the distro to read its home.
func Resolve(ctx context.Context, t Target) (Target, error) {
	if t.Kind != WSL {
		return t, nil
	}
	home, err := wsl.Home(ctx, t.Distro)
	if err != nil {
		return t, err
	}
	return ForDistro(wsl.Distro{Name: t.Distro, Running: t.Running}, home), nil
}
