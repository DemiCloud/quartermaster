package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetPlugin(t *testing.T) {
	const src = "{\n  \"model\": \"x\",\n  \"enabledPlugins\": {\n    \"p@m\": true,\n    \"q@m\": false\n  },\n  \"z\": 1\n}\n"
	tests := []struct {
		name    string
		plugin  string
		on      bool
		want    string // substring expected in the result
		wantErr bool
	}{
		{"disable", "p@m", false, "\"p@m\": false,\n    \"q@m\": false", false},
		{"enable", "q@m", true, "\"p@m\": true,\n    \"q@m\": true", false},
		{"unknown", "nope@m", true, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			sp := filepath.Join(dir, "settings.json")
			if err := os.WriteFile(sp, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			state := filepath.Join(dir, "state")
			err := SetPlugin(sp, state, tc.plugin, tc.on, time.Unix(0, 0))
			got, _ := os.ReadFile(sp)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error")
				}
				if string(got) != src {
					t.Fatal("settings changed on error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), tc.want) {
				t.Fatalf("got\n%s\nwant substring %q", got, tc.want)
			}
			if !strings.Contains(string(got), "\"model\": \"x\"") || !strings.Contains(string(got), "\"z\": 1") {
				t.Fatalf("other keys lost:\n%s", got)
			}
			bk, _ := filepath.Glob(filepath.Join(state, "backups", "*.json"))
			if len(bk) != 1 {
				t.Fatalf("backups = %v", bk)
			}
			if b, _ := os.ReadFile(bk[0]); string(b) != src {
				t.Fatal("backup differs from original")
			}
		})
	}
}
