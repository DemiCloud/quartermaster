package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func runQM(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errw)
	return code, out.String(), errw.String()
}

func TestAuthSetListRm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	dir := t.TempDir()
	t.Setenv("QM_CREDENTIALS", filepath.Join(dir, "c.json"))
	t.Setenv("QM_POLICY", filepath.Join(dir, "none.toml"))
	t.Setenv("GROQ_TEST", "")

	const secret = "sk-very-secret-value"
	if code, _, e := runQM(t, secret+"\n", "auth", "set", "gemini"); code != 0 {
		t.Fatalf("set = %d: %s", code, e)
	}
	// With a usable keyring the secret is in the encrypted file beside c.json.
	fi, err := os.Stat(filepath.Join(dir, "c.json"))
	if os.IsNotExist(err) {
		fi, err = os.Stat(filepath.Join(dir, "credentials.enc"))
	}
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("store file: %v %v", fi, err)
	}

	code, out, e := runQM(t, "", "auth", "list")
	if code != 0 {
		t.Fatalf("list = %d: %s", code, e)
	}
	if strings.Contains(out+e, secret) {
		t.Fatal("list output leaks the secret")
	}
	// Default policy references store:gemini (stored) and store:groq (missing).
	if !strings.Contains(out, "gemini") || !strings.Contains(out, "missing") {
		t.Errorf("list output unexpected:\n%s", out)
	}

	if code, _, _ := runQM(t, "", "auth", "rm", "gemini"); code != 0 {
		t.Fatalf("rm = %d", code)
	}
	if code, _, _ := runQM(t, "", "auth", "rm", "gemini"); code != 1 {
		t.Errorf("second rm = %d, want 1", code)
	}
}

func TestAuthUsageErrors(t *testing.T) {
	t.Setenv("QM_CREDENTIALS", filepath.Join(t.TempDir(), "c.json"))
	for _, args := range [][]string{{"auth"}, {"auth", "set"}, {"auth", "bogus"}} {
		if code, _, _ := runQM(t, "", args...); code != 2 {
			t.Errorf("%v = %d, want 2", args, code)
		}
	}
	if code, _, _ := runQM(t, "", "auth", "set", "x"); code != 1 {
		t.Error("set with empty stdin should fail")
	}
}

func TestAuthTest(t *testing.T) {
	const secret = "sk-test-secret"
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if gotAuth != "Bearer "+secret {
			w.WriteHeader(401)
			w.Write([]byte("rejected " + gotAuth))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	pf := filepath.Join(dir, "ladder.toml")
	t.Setenv("QM_POLICY", pf)
	t.Setenv("QM_CREDENTIALS", filepath.Join(dir, "c.json"))
	body := "[[backend]]\nname = \"svc\"\nclass = \"openai\"\nurl = \"" + srv.URL + "\"\nmodel = \"m\"\ncredential = \"store:svc\"\n" +
		"[[backend]]\nname = \"nb\"\nclass = \"kaggle\"\nmodel = \"m\"\n" +
		"[[tier]]\nname = \"t\"\nbackends = [\"svc\", \"nb\"]\n"
	os.WriteFile(pf, []byte(body), 0o600)

	if code, _, _ := runQM(t, "", "auth", "test", "svc"); code != 1 {
		t.Fatalf("missing credential should fail, got %d", code)
	}
	runQM(t, "wrong-key\n", "auth", "set", "svc")
	code, out, e := runQM(t, "", "auth", "test", "svc")
	if code != 1 || strings.Contains(out+e, "wrong-key") {
		t.Fatalf("bad key: code=%d out=%q err=%q", code, out, e)
	}
	runQM(t, secret+"\n", "auth", "set", "svc")
	code, out, e = runQM(t, "", "auth", "test", "svc")
	if code != 0 || !strings.Contains(out, "svc: ok") || strings.Contains(out+e, secret) {
		t.Fatalf("good key: code=%d out=%q err=%q", code, out, e)
	}
	if code, _, e := runQM(t, "", "auth", "test", "nb"); code != 1 || !strings.Contains(e, "no adapter") {
		t.Fatalf("unsupported class: %d %q", code, e)
	}
	if code, _, _ := runQM(t, "", "auth", "test", "ghost"); code != 1 {
		t.Fatalf("unknown backend: %d", code)
	}
}
