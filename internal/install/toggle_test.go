package install

import (
	"os"
	"strings"
	"testing"
)

func TestSetListed(t *testing.T) {
	const src = "{\n  \"model\": \"x\",\n  \"permissions\": {\n    \"deny\": [\n      \"Bash(rm)\",\n      \"Skill(a)\",\n      \"Agent(s)\"\n    ],\n    \"allow\": []\n  },\n  \"disabledMcpServers\": [\n    \"m1\"\n  ],\n  \"z\": 1\n}\n"
	const bare = "{\n  \"model\": \"x\"\n}\n"
	tests := []struct {
		name    string
		src     string
		call    string // skill | agent | mcp
		item    string
		on      bool
		want    []string // substrings of result
		notWant []string
		changed bool
	}{
		{"skill enable removes deny", src, "skill", "a", true, []string{"\"Bash(rm)\",\n      \"Agent(s)\"", "\"allow\": []", "\"z\": 1"}, []string{"Skill(a)"}, true},
		{"skill disable adds deny", src, "skill", "b", false, []string{"\"Agent(s)\",\n      \"Skill(b)\"\n    ]"}, nil, true},
		{"skill disable idempotent", src, "skill", "a", false, nil, nil, false},
		{"skill enable idempotent", src, "skill", "zz", true, nil, nil, false},
		{"agent disable", src, "agent", "t", false, []string{"\"Agent(t)\""}, nil, true},
		{"agent enable", src, "agent", "s", true, nil, []string{"Agent(s)"}, true},
		{"skill disable creates path", bare, "skill", "a", false, []string{"\"permissions\": {\n    \"deny\": [\n      \"Skill(a)\""}, nil, true},
		{"skill enable with no permissions", bare, "skill", "a", true, nil, nil, false},
		{"mcp disable", src, "mcp", "m2", false, []string{"\"m1\",\n    \"m2\""}, nil, true},
		{"mcp enable", src, "mcp", "m1", true, []string{"\"disabledMcpServers\": []"}, []string{"m1"}, true},
		{"mcp disable creates key", bare, "mcp", "m", false, []string{"\"disabledMcpServers\": [\n    \"m\""}, nil, true},
		{"mcp disable idempotent", src, "mcp", "m1", false, nil, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sp, state := setup(t, tc.src)
			var err error
			switch tc.call {
			case "skill":
				err = SetSkill(sp, state, tc.item, tc.on, t0)
			case "agent":
				err = SetAgent(sp, state, tc.item, tc.on, t0)
			case "mcp":
				err = SetMCP(sp, state, tc.item, tc.on, t0)
			}
			if err != nil {
				t.Fatal(err)
			}
			got := read(t, sp)
			if !tc.changed {
				if got != tc.src {
					t.Fatalf("file changed:\n%s", got)
				}
				return
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in\n%s", w, got)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(got, w) {
					t.Errorf("unexpected %q in\n%s", w, got)
				}
			}
			if !strings.Contains(got, "\"model\": \"x\"") {
				t.Errorf("unrelated key lost:\n%s", got)
			}
			ents, _ := os.ReadDir(state + "/backups")
			if len(ents) != 1 {
				t.Fatalf("backups = %d", len(ents))
			}
			if b := read(t, state+"/backups/"+ents[0].Name()); b != tc.src {
				t.Fatal("backup differs from original")
			}
			if fi, _ := os.Stat(state + "/backups/" + ents[0].Name()); fi.Mode().Perm()&0o077 != 0 && !isWindows() {
				t.Fatalf("backup mode %v", fi.Mode())
			}
		})
	}
}

func TestSetListedErrors(t *testing.T) {
	tests := []struct{ name, src string }{
		{"deny not array", `{"permissions":{"deny":"x"}}`},
		{"permissions not object", `{"permissions":[]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sp, state := setup(t, tc.src)
			if err := SetSkill(sp, state, "a", false, t0); err == nil {
				t.Fatal("want error")
			}
			if read(t, sp) != tc.src {
				t.Fatal("settings changed on error")
			}
		})
	}
	if err := SetMCP("/nonexistent/settings.json", t.TempDir(), "m", false, t0); err == nil {
		t.Fatal("missing settings must error")
	}
}
