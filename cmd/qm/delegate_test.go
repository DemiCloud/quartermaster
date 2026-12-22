package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/demicloud/quartermaster/internal/cred"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/policy"
)

func fakeServer(t *testing.T, status int, tag string, hits *int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"` + tag + `"}}],"usage":{"prompt_tokens":4,"completion_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newDispatcher(t *testing.T, toml string) dispatcher {
	t.Helper()
	dir := t.TempDir()
	p, err := policy.Parse(strings.NewReader(toml))
	if err != nil {
		t.Fatal(err)
	}
	return dispatcher{
		pol:       p,
		store:     cred.Store{Path: filepath.Join(dir, "c.json")},
		logPath:   filepath.Join(dir, "log.jsonl"),
		markerDir: filepath.Join(dir, "markers"),
		now:       time.Now,
	}
}

func be(name, class, url string, public bool) string {
	s := "[[backend]]\nname = \"" + name + "\"\nclass = \"" + class + "\"\nurl = \"" + url + "\"\nmodel = \"m\"\n"
	if public {
		s += "public_only = true\n"
	}
	return s
}

func TestDelegateFallsThroughAndLogs(t *testing.T) {
	var h1, h2 int
	bad := fakeServer(t, 429, "", &h1)
	good := fakeServer(t, 200, "answer", &h2)
	d := newDispatcher(t, be("a", "llamacpp", bad.URL, false)+be("b", "llamacpp", good.URL, false)+
		"[[tier]]\nname = \"one\"\nbackends = [\"a\"]\n[[tier]]\nname = \"two\"\nbackends = [\"b\"]\n")
	var errw bytes.Buffer
	text, err := d.run(context.Background(), "hi", delegateOpts{}, &errw)
	if err != nil || text != "answer" || h1 != 1 || h2 != 1 {
		t.Fatalf("text=%q err=%v hits=%d,%d", text, err, h1, h2)
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if len(ev) != 2 || ev[0].Tier != "one" || !ev[0].Failed() || ev[1].Tier != "two" || ev[1].Tin != 4 {
		t.Fatalf("log = %+v", ev)
	}
	for _, m := range []string{"one", "two"} {
		if _, err := os.Stat(filepath.Join(d.markerDir, m)); err != nil {
			t.Errorf("marker %s missing", m)
		}
	}
}

func TestDelegateClass(t *testing.T) {
	var h int
	s := fakeServer(t, 200, "ok", &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	if _, err := d.run(context.Background(), "p", delegateOpts{Class: "read"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if len(ev) != 1 || ev[0].Class != "read" {
		t.Fatalf("log = %+v", ev)
	}
	for _, bad := range []string{"Read", "two words", "fix the bug in auth.go"} {
		if _, err := d.run(context.Background(), "p", delegateOpts{Class: bad}, &bytes.Buffer{}); err == nil || h != 1 {
			t.Errorf("class %q: err=%v hits=%d, want rejection before any call", bad, err, h)
		}
	}
}

func TestDelegateSup(t *testing.T) {
	var h int
	s := fakeServer(t, 200, "ok", &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	if _, err := d.run(context.Background(), "p", delegateOpts{Sup: "opus"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if len(ev) != 1 || ev[0].Sup != "opus" {
		t.Fatalf("log = %+v", ev)
	}
	for _, bad := range []string{"Opus", "two words", "claude opus 5.5 please"} {
		if _, err := d.run(context.Background(), "p", delegateOpts{Sup: bad}, &bytes.Buffer{}); err == nil || h != 1 {
			t.Errorf("sup %q: err=%v hits=%d, want rejection before any call", bad, err, h)
		}
	}
}

func TestDelegateStripsTerminalEscapes(t *testing.T) {
	var h int
	s := fakeServer(t, 200, `\u001b[31mred\u001b[0m\u001b]0;pwn\u0007 ok`, &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	text, err := d.run(context.Background(), "p", delegateOpts{}, &bytes.Buffer{})
	if err != nil || text != "red ok" {
		t.Fatalf("text=%q err=%v", text, err)
	}
}

func TestDelegateSecretsStayLoopback(t *testing.T) {
	// "far" is an RFC 5737 address that must never be dialed.
	var local int
	l := fakeServer(t, 200, "L", &local)
	toml := be("far", "llamacpp", "http://192.0.2.1:9", false) + be("near", "llamacpp", l.URL, false) +
		"[[tier]]\nname = \"t\"\nbackends = [\"far\", \"near\"]\n"
	d := newDispatcher(t, toml)
	var errw bytes.Buffer
	text, err := d.run(context.Background(), "API_KEY=aaaaaaaaaaaaaaaaaaaa", delegateOpts{}, &errw)
	if err != nil || text != "L" || local != 1 {
		t.Fatalf("text=%q err=%v local=%d", text, err, local)
	}
	if !strings.Contains(errw.String(), "secret assignment") || strings.Contains(errw.String(), "aaaaaaaa") {
		t.Fatalf("errw = %q", errw.String())
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if len(ev) < 1 || ev[0].Agent != "far" || ev[0].Skipped != "secret" {
		t.Fatalf("log = %+v", ev)
	}
}

func TestDelegatePrivateSkipsPublicOnly(t *testing.T) {
	var pub, loc int
	ps := fakeServer(t, 200, "public", &pub)
	ls := fakeServer(t, 200, "local", &loc)
	d := newDispatcher(t, be("pub", "llamacpp", ps.URL, true)+be("loc", "llamacpp", ls.URL, false)+
		"[[tier]]\nname = \"t\"\nbackends = [\"pub\", \"loc\"]\n")
	text, err := d.run(context.Background(), "secret", delegateOpts{Private: true}, &bytes.Buffer{})
	if err != nil || text != "local" || pub != 0 {
		t.Fatalf("text=%q err=%v pub=%d", text, err, pub)
	}
	d2 := newDispatcher(t, be("pub", "llamacpp", ps.URL, true)+"[[tier]]\nname = \"t\"\nbackends = [\"pub\"]\n")
	if _, err := d2.run(context.Background(), "secret", delegateOpts{Private: true}, &bytes.Buffer{}); err == nil || pub != 0 {
		t.Fatalf("only public backend must not be called for private input: err=%v pub=%d", err, pub)
	}
}

func TestDelegateTierFlagAndUnsupported(t *testing.T) {
	var h int
	s := fakeServer(t, 200, "x", &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[backend]]\nname = \"c\"\nclass = \"claude\"\nmodel = \"haiku\"\n"+
		"[[tier]]\nname = \"t1\"\nbackends = [\"a\"]\n[[tier]]\nname = \"t2\"\nbackends = [\"c\"]\n")
	if _, err := d.run(context.Background(), "p", delegateOpts{Tier: "nope"}, &bytes.Buffer{}); err == nil {
		t.Fatal("unknown tier must error")
	}
	if _, err := d.run(context.Background(), "p", delegateOpts{Tier: "t2"}, &bytes.Buffer{}); err == nil || h != 0 {
		t.Fatalf("claude-only tier has no adapter: err=%v hits=%d", err, h)
	}
}

func TestDelegateLeastUsedOrder(t *testing.T) {
	var ha, hb int
	a := fakeServer(t, 200, "A", &ha)
	b := fakeServer(t, 200, "B", &hb)
	d := newDispatcher(t, be("a", "llamacpp", a.URL, false)+be("b", "llamacpp", b.URL, false)+
		"[[tier]]\nname = \"t\"\nspread = \"least-used-today\"\nbackends = [\"a\", \"b\"]\n")
	var got []string
	for i := 0; i < 4; i++ {
		text, err := d.run(context.Background(), "p", delegateOpts{}, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, text)
	}
	if strings.Join(got, "") != "ABAB" {
		t.Fatalf("order = %v", got)
	}
}

func TestDelegateCLI(t *testing.T) {
	t.Setenv("QM_POLICY", filepath.Join(t.TempDir(), "none.toml"))
	if code, _, e := runQM(t, "", "delegate"); code != 2 || !strings.Contains(e, "no prompt") {
		t.Fatalf("empty stdin: %d %q", code, e)
	}
}

func TestDelegateExhaustedLogsEscalation(t *testing.T) {
	var h int
	s := fakeServer(t, 500, "", &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	if _, err := d.run(context.Background(), "p", delegateOpts{}, &bytes.Buffer{}); err == nil {
		t.Fatal("want error")
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if n := len(ev); n != 2 || !ev[1].Escalated {
		t.Fatalf("log = %+v", ev)
	}
}

func TestDelegateLogsSkipsAndSharesID(t *testing.T) {
	var pub, loc int
	ps := fakeServer(t, 200, "public", &pub)
	ls := fakeServer(t, 200, "local", &loc)
	d := newDispatcher(t, be("pub", "llamacpp", ps.URL, true)+
		"[[backend]]\nname = \"c\"\nclass = \"claude\"\nmodel = \"haiku\"\n"+be("loc", "llamacpp", ls.URL, false)+
		"[[tier]]\nname = \"t\"\nbackends = [\"pub\", \"c\", \"loc\"]\n")
	_, id, err := d.exec(context.Background(), "p", delegateOpts{Private: true}, &bytes.Buffer{})
	if err != nil || id == "" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	ev, _ := dlog.ReadAll(d.logPath)
	want := []struct{ agent, skipped string }{{"pub", "public_only"}, {"c", "unsupported"}, {"loc", ""}}
	if len(ev) != len(want) {
		t.Fatalf("log = %+v", ev)
	}
	for i, w := range want {
		if ev[i].ID != id || ev[i].Tier != "t" || ev[i].Agent != w.agent || ev[i].Skipped != w.skipped {
			t.Errorf("event %d = %+v, want %+v with id %s", i, ev[i], w, id)
		}
	}
}

func TestDelegateMissingCredentialIsASkip(t *testing.T) {
	var h int
	s := fakeServer(t, 200, "x", &h)
	d := newDispatcher(t, "[[backend]]\nname = \"a\"\nclass = \"llamacpp\"\nurl = \""+s.URL+"\"\nmodel = \"m\"\ncredential = \"store:nokey\"\n"+
		"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	if _, err := d.run(context.Background(), "p", delegateOpts{}, &bytes.Buffer{}); err == nil || h != 0 {
		t.Fatalf("err=%v hits=%d", err, h)
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if len(ev) != 2 || ev[0].Skipped != "credential" || ev[0].Failed() || !ev[1].Escalated || ev[1].Tier != "t" || ev[0].ID != ev[1].ID {
		t.Fatalf("log = %+v", ev)
	}
}

func TestSkipsDoNotCountAsUsage(t *testing.T) {
	var ha, hb int
	a := fakeServer(t, 200, "A", &ha)
	b := fakeServer(t, 200, "B", &hb)
	d := newDispatcher(t, be("a", "llamacpp", a.URL, true)+be("b", "llamacpp", b.URL, false)+
		"[[tier]]\nname = \"t\"\nspread = \"least-used-today\"\nbackends = [\"a\", \"b\"]\n")
	for i := 0; i < 2; i++ { // private: a is skipped each time, b answers
		if text, err := d.run(context.Background(), "p", delegateOpts{Private: true}, &bytes.Buffer{}); err != nil || text != "B" {
			t.Fatalf("text=%q err=%v", text, err)
		}
	}
	if text, _ := d.run(context.Background(), "p", delegateOpts{}, &bytes.Buffer{}); text != "A" {
		t.Fatalf("a was skipped, not used: want it first, got %q", text)
	}
}

func TestParseDelegateArgsPrivateByDefault(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		tier    string
		private bool
	}{
		{"default", nil, "", true},
		{"public opt-out", []string{"--public"}, "", false},
		{"tier", []string{"-t", "local"}, "local", true},
		{"tier and public", []string{"-t", "groq", "--public"}, "groq", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, err := parseDelegateArgs(tc.args, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			if o.Tier != tc.tier || o.Private != tc.private {
				t.Fatalf("got %+v, want tier=%q private=%v", o, tc.tier, tc.private)
			}
		})
	}
	if _, err := parseDelegateArgs([]string{"--private"}, &bytes.Buffer{}); err == nil {
		t.Fatal("--private flag should no longer exist")
	}
}

func TestRecordOutcome(t *testing.T) {
	var h int
	s := fakeServer(t, 200, "x", &h)
	d := newDispatcher(t, be("a", "llamacpp", s.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	_, id, _ := d.exec(context.Background(), "p", delegateOpts{}, &bytes.Buffer{})
	for _, tc := range []struct {
		id, outcome string
		ok          bool
	}{
		{id, "accepted", true},
		{id, "rejected", true}, // later report overrides
		{id, "great", false},
		{"nope", "accepted", false},
	} {
		if err := recordOutcome(d.logPath, tc.id, tc.outcome); (err == nil) != tc.ok {
			t.Errorf("recordOutcome(%q,%q) err=%v", tc.id, tc.outcome, err)
		}
	}
	ev, _ := dlog.ReadAll(d.logPath)
	if n := len(ev); n != 3 || ev[2].Outcome != "rejected" || ev[2].ID != id {
		t.Fatalf("log = %+v", ev)
	}
}
