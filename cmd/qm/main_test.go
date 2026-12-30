package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QM_LOG", filepath.Join(dir, "log.jsonl"))
	t.Setenv("HOME", dir)                                  // empty marker dir: ladder must deny
	t.Setenv("QM_POLICY", filepath.Join(dir, "none.toml")) // defaults, not the user's real policy

	tests := []struct {
		name     string
		args     []string
		stdin    string
		wantRC   int
		wantOut  string
		wantNone bool
	}{
		{"no args", nil, "", 2, "", true},
		{"version", []string{"version"}, "", 0, "qm ", false},
		{"bad subcommand", []string{"nope"}, "", 2, "", true},
		{"hook garbage fails open", []string{"hook", "pretool-agent"}, "garbage", 0, "", true},
		{"hook no sub fails open", []string{"hook"}, "{}", 0, "", true},
		{"ladder denies", []string{"hook", "pretool-agent"},
			`{"tool_name":"Agent","tool_input":{"subagent_type":"worker"}}`, 0, `"permissionDecision":"deny"`, false},
		{"ladder exempt", []string{"hook", "pretool-agent"},
			`{"tool_name":"Agent","tool_input":{"subagent_type":"web-fetch"}}`, 0, "", true},
		{"stats empty log", []string{"stats"}, "", 0, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errw bytes.Buffer
			rc := run(tc.args, strings.NewReader(tc.stdin), &out, &errw)
			if rc != tc.wantRC {
				t.Fatalf("rc=%d want %d (stderr %q)", rc, tc.wantRC, errw.String())
			}
			if tc.wantNone && out.Len() != 0 {
				t.Fatalf("expected no stdout, got %q", out.String())
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Fatalf("stdout %q missing %q", out.String(), tc.wantOut)
			}
		})
	}
}

func TestPostToolRecords(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log.jsonl")
	t.Setenv("QM_LOG", log)
	in := `{"tool_name":"Agent","tool_input":{"subagent_type":"scout","model":"haiku"},"tool_response":{"totalTokens":42},"cwd":"/a/b"}`
	var out, errw bytes.Buffer
	if rc := run([]string{"hook", "posttool"}, strings.NewReader(in), &out, &errw); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	b, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(b), `"tier":"claude-sub"`) {
		t.Fatalf("log not written: %v %q", err, b)
	}
}

func TestPolicyCheck(t *testing.T) {
	dir := t.TempDir()
	pf := filepath.Join(dir, "ladder.toml")
	t.Setenv("QM_POLICY", pf)
	run1 := func() (int, string) {
		var out, errw bytes.Buffer
		rc := run([]string{"policy", "check"}, strings.NewReader(""), &out, &errw)
		return rc, out.String() + errw.String()
	}
	if rc, o := run1(); rc != 0 || !strings.Contains(o, "defaults are valid") {
		t.Fatalf("missing file: rc=%d %q", rc, o)
	}
	os.WriteFile(pf, []byte("[ladder]\nwindow = \"10m\"\n"), 0o600)
	if rc, o := run1(); rc != 0 || !strings.Contains(o, "ok") {
		t.Fatalf("valid: rc=%d %q", rc, o)
	}
	os.WriteFile(pf, []byte("bogus = 1\n"), 0o600)
	if rc, _ := run1(); rc != 1 {
		t.Fatalf("unknown key should fail, rc=%d", rc)
	}
}

func TestMarkersFromPolicy(t *testing.T) {
	dir := t.TempDir()
	pf := filepath.Join(dir, "ladder.toml")
	t.Setenv("QM_POLICY", pf)
	os.WriteFile(pf, []byte("[ladder]\nwindow = \"10m\"\nexempt_agents = [\"x\"]\n"), 0o600)
	m := markers()
	if len(m.Required) != 2 || m.Required[0].Name != "local" || m.Required[0].Window.Minutes() != 10 || len(m.Exempt) != 1 || m.Exempt[0] != "x" {
		t.Fatalf("markers = %+v", m)
	}
	os.WriteFile(pf, []byte("bogus = 1\n"), 0o600)
	if m := markers(); len(m.Required) != 2 || m.Required[0].Window.Minutes() != 30 {
		t.Fatalf("bad policy must fall back to defaults, got %+v", m)
	}
}

func TestMarkersCustomTiers(t *testing.T) {
	dir := t.TempDir()
	pf := filepath.Join(dir, "ladder.toml")
	t.Setenv("QM_POLICY", pf)
	body := "[[backend]]\nname = \"box\"\nclass = \"llamacpp\"\nurl = \"http://192.0.2.1:8080\"\n" +
		"[[tier]]\nname = \"garage\"\nbackends = [\"box\"]\nrequired = true\nwindow = \"5m\"\n" +
		"[[backend]]\nname = \"box2\"\nclass = \"llamacpp\"\nurl = \"http://192.0.2.2:8080\"\n" +
		"[[tier]]\nname = \"spare\"\nbackends = [\"box2\"]\n"
	os.WriteFile(pf, []byte(body), 0o600)
	m := markers()
	if len(m.Required) != 1 || m.Required[0].Name != "garage" || m.Required[0].Window.Minutes() != 5 {
		t.Fatalf("markers = %+v", m)
	}
	o := statsOptions(loadPolicy())
	if len(o.Order) != 2 || o.Order[0] != "garage" || len(o.Claude) != 0 {
		t.Fatalf("stats options = %+v", o)
	}
}

func TestEditRules(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QM_RULES_DIR", dir)
	t.Setenv("QM_STATE", t.TempDir())
	var out, errw bytes.Buffer
	if rc := run([]string{"rules", "add", "go", "*.go"}, nil, &out, &errw); rc != 0 {
		t.Fatalf("add: rc=%d %s", rc, errw.String())
	}
	if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules", "go.md"), []byte("- table-driven tests\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := `{"tool_name":"Edit","session_id":"s1","tool_input":{"file_path":"/x/a.go"}}`
	out.Reset()
	run([]string{"hook", "pretool-edit"}, strings.NewReader(in), &out, &errw)
	if !strings.Contains(out.String(), "table-driven tests") {
		t.Fatalf("first edit: %q", out.String())
	}
	out.Reset()
	run([]string{"hook", "pretool-edit"}, strings.NewReader(in), &out, &errw)
	if out.Len() != 0 {
		t.Errorf("second edit should inject nothing: %q", out.String())
	}
	out.Reset()
	run([]string{"rules", "list"}, nil, &out, &errw)
	if !strings.Contains(out.String(), "go") || !strings.Contains(out.String(), "*.go") {
		t.Errorf("list: %q", out.String())
	}
}

func TestEditRulesBadFileLogged(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log.jsonl")
	t.Setenv("QM_LOG", log)
	t.Setenv("QM_RULES_DIR", dir)
	t.Setenv("QM_STATE", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "rules.toml"), []byte("not [valid toml"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	in := `{"tool_name":"Edit","session_id":"s1","tool_input":{"file_path":"/x/a.go"}}`
	if rc := run([]string{"hook", "pretool-edit"}, strings.NewReader(in), &out, &errw); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if out.Len() != 0 {
		t.Errorf("bad rules file must inject nothing: %q", out.String())
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), `"hook":"pretool-edit","verdict":"error"`) {
		t.Fatalf("log %q missing pretool-edit error", b)
	}
}

func TestHookTelemetry(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log.jsonl")
	t.Setenv("QM_LOG", log)
	t.Setenv("HOME", dir)
	t.Setenv("QM_POLICY", filepath.Join(dir, "none.toml"))
	tests := []struct {
		name  string
		hook  string
		stdin string
		want  string
	}{
		{"deny logged", "pretool-agent", `{"tool_name":"Agent","tool_input":{"subagent_type":"worker"}}`, `"hook":"pretool-agent","verdict":"deny"`},
		{"parse error logged", "pretool-bash", "garbage", `"hook":"pretool-bash","verdict":"error"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errw bytes.Buffer
			if rc := run([]string{"hook", tc.hook}, strings.NewReader(tc.stdin), &out, &errw); rc != 0 {
				t.Fatalf("rc=%d", rc)
			}
			b, _ := os.ReadFile(log)
			if !strings.Contains(string(b), tc.want) {
				t.Fatalf("log %q missing %q", b, tc.want)
			}
		})
	}
	t.Run("allow not logged", func(t *testing.T) {
		before, _ := os.ReadFile(log)
		var out, errw bytes.Buffer
		run([]string{"hook", "pretool-agent"}, strings.NewReader(`{"tool_input":{"subagent_type":"web-fetch"}}`), &out, &errw)
		after, _ := os.ReadFile(log)
		if string(before) != string(after) {
			t.Fatalf("allow wrote to log: %q", after)
		}
	})
}

func TestHookBypassLogged(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log.jsonl")
	t.Setenv("QM_LOG", log)
	t.Setenv("HOME", dir)
	t.Setenv("QM_POLICY", filepath.Join(dir, "none.toml"))
	tests := []struct {
		name, cmd string
		want      string
	}{
		{"comment bypass", "cat x.txt # builtin-insufficient: need raw bytes here", `"hook":"pretool-bash","verdict":"bypass"`},
		{"clean command", "ls -la", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			os.Remove(log)
			in := `{"tool_name":"Bash","tool_input":{"command":"` + tc.cmd + `"}}`
			var out, errw bytes.Buffer
			run([]string{"hook", "pretool-bash"}, strings.NewReader(in), &out, &errw)
			b, _ := os.ReadFile(log)
			if tc.want == "" && len(b) != 0 || !strings.Contains(string(b), tc.want) {
				t.Fatalf("log %q, want %q", b, tc.want)
			}
		})
	}
}

func TestHookShadowMode(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log.jsonl")
	pol := filepath.Join(dir, "ladder.toml")
	if err := os.WriteFile(pol, []byte("[ladder]\nshadow = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QM_LOG", log)
	t.Setenv("HOME", dir)
	t.Setenv("QM_POLICY", pol)
	var out, errw bytes.Buffer
	in := `{"tool_name":"Agent","tool_input":{"subagent_type":"worker"}}`
	if rc := run([]string{"hook", "pretool-agent"}, strings.NewReader(in), &out, &errw); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if out.Len() != 0 {
		t.Fatalf("shadow mode must not deny, got %q", out.String())
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), `"verdict":"would_deny"`) {
		t.Fatalf("log %q missing would_deny", b)
	}
}

func TestPolicySimulate(t *testing.T) {
	t.Setenv("QM_POLICY", filepath.Join(t.TempDir(), "ladder.toml"))
	t.Setenv("QM_LOG", filepath.Join(t.TempDir(), "log.jsonl"))
	cases := []struct {
		name string
		args []string
		in   string
		want string
	}{
		{"raw grep denied", []string{"policy", "simulate", "-t", "Bash", "-c", "grep foo bar.txt"}, "", "deny pretool-bash"},
		{"plain command allowed", []string{"policy", "simulate", "-t", "Bash", "-c", "ls"}, "", "allow pretool-bash"},
		{"payload on stdin", []string{"policy", "simulate"}, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, "allow pretool-bash"},
		{"long write denied", []string{"policy", "simulate"}, `{"tool_name":"Write","cwd":` + jsonStr(t.TempDir()) + `,"tool_input":{"file_path":"/x/a.go","content":"` + strings.Repeat("l\\n", 30) + `"}}`, "deny pretool-file"},
		{"short write allowed", []string{"policy", "simulate"}, `{"tool_name":"Write","cwd":` + jsonStr(t.TempDir()) + `,"tool_input":{"file_path":"/x/a.go","content":"a\\nb"}}`, "allow pretool-file"},
		{"scratch write exempt", []string{"policy", "simulate"}, `{"tool_name":"Write","cwd":` + jsonStr(t.TempDir()) + `,"tool_input":{"file_path":"/x/.scratch/a.md","content":"` + strings.Repeat("l\\n", 30) + `"}}`, "allow pretool-file"},
	}
	for _, c := range cases {
		var out, errw bytes.Buffer
		rc := run(c.args, strings.NewReader(c.in), &out, &errw)
		if rc != 0 || !strings.HasPrefix(out.String(), c.want) {
			t.Errorf("%s: rc=%d out=%q err=%q", c.name, rc, out.String(), errw.String())
		}
	}
	if _, err := os.Stat(os.Getenv("QM_LOG")); err == nil {
		t.Error("simulate wrote the delegation log")
	}
}

// jsonStr quotes s as a JSON string; Windows paths hold backslashes.
func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
