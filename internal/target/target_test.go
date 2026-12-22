package target

import (
	"context"
	"runtime"
	"testing"

	"github.com/DemiCloud/DemiBase/wsl"
)

func TestSkip(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"Ubuntu", false}, {"docker-desktop", true}, {"docker-desktop-data", true}, {"Debian", false},
	} {
		if got := Skip(tc.name); got != tc.want {
			t.Errorf("Skip(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFilter(t *testing.T) {
	got := filter([]wsl.Distro{{Name: "Ubuntu", Running: true}, {Name: "docker-desktop"}, {Name: "Debian"}})
	if len(got) != 2 || got[0].Name != "Ubuntu" || !got[0].Running || got[1].Distro != "Debian" || got[1].Kind != WSL {
		t.Fatalf("filter = %+v", got)
	}
}

func TestForDistro(t *testing.T) {
	tg := ForDistro(wsl.Distro{Name: "Ubuntu", Running: true}, "/home/alice")
	if tg.Kind != WSL || tg.Distro != "Ubuntu" || !tg.Running {
		t.Fatalf("target = %+v", tg)
	}
	for field, v := range map[string]string{"claude": tg.Claude, "log": tg.Log, "state": tg.State} {
		if v == "" {
			t.Errorf("%s path empty", field)
		}
	}
	if want := wsl.UNC("Ubuntu", "/home/alice/.claude"); tg.Claude != want {
		t.Errorf("Claude = %q, want %q", tg.Claude, want)
	}
	if want := wsl.UNC("Ubuntu", "/home/alice/.local/share/delegation/log.jsonl"); tg.Log != want {
		t.Errorf("Log = %q, want %q", tg.Log, want)
	}
}

func TestLocalTarget(t *testing.T) {
	tg := LocalTarget("/c", "/l", "/s")
	if tg.Kind != Local || tg.Name != "Local" || tg.Claude != "/c" || tg.Log != "/l" || tg.State != "/s" {
		t.Fatalf("target = %+v", tg)
	}
	got, err := Resolve(context.Background(), tg)
	if err != nil || got != tg {
		t.Fatalf("Resolve local = %+v, %v", got, err)
	}
}

func TestDistrosOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs wsl.exe absent")
	}
	if _, err := Distros(context.Background()); err == nil {
		t.Fatal("expected error off Windows")
	}
}
