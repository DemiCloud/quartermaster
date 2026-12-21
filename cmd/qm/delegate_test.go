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
