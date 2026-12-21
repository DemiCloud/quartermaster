package backend

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const okBody = `{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":7,"completion_tokens":3}}`

func TestChatPathsAndAuth(t *testing.T) {
	tests := []struct {
		name     string
		spec     Spec
		wantPath string
		wantAuth string
	}{
		{"openai", Spec{Class: "openai", Model: "m", Key: "k1"}, "/v1/chat/completions", "Bearer k1"},
		{"ollama", Spec{Class: "ollama", Model: "m"}, "/v1/chat/completions", ""},
		{"llamacpp", Spec{Class: "llamacpp"}, "/v1/chat/completions", ""},
		{"cloudflare", Spec{Class: "cloudflare", Model: "m", Key: "k2", Account: "acct"}, "/client/v4/accounts/acct/ai/v1/chat/completions", "Bearer k2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotAuth, gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
				b, _ := io.ReadAll(r.Body)
				gotBody = string(b)
				w.Write([]byte(okBody))
			}))
			defer srv.Close()
			s := tc.spec
			s.URL = srv.URL
			if s.Class == "openai" {
				s.URL += "/v1"
			}
			res, err := Client{}.Chat(context.Background(), s, "ping")
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != "hi" || res.Tin != 7 || res.Tout != 3 {
				t.Fatalf("result = %+v", res)
			}
			if gotPath != tc.wantPath || gotAuth != tc.wantAuth {
				t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
			}
			if !strings.Contains(gotBody, `"ping"`) {
				t.Fatalf("body = %s", gotBody)
			}
		})
	}
}

func TestChatErrorsDoNotLeakKey(t *testing.T) {
	const key = "sk-secret-123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		w.Write([]byte("bad key " + key))
	}))
	defer srv.Close()
	_, err := Client{}.Chat(context.Background(), Spec{Class: "openai", URL: srv.URL, Key: key}, "x")
	var he *HTTPError
	if !errors.As(err, &he) || !he.RateLimited() {
		t.Fatalf("want rate-limited HTTPError, got %v", err)
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaks key: %v", err)
	}

	srv.Close()
	_, err = Client{}.Chat(context.Background(), Spec{Class: "openai", URL: srv.URL, Key: key}, "x")
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("transport error must fail without key: %v", err)
	}
}

func TestChatBadInputs(t *testing.T) {
	if _, err := (Client{}).Chat(context.Background(), Spec{Class: "cloudflare"}, "x"); err == nil {
		t.Fatal("cloudflare without account must fail")
	}
	if _, err := (Client{}).Chat(context.Background(), Spec{Class: "kaggle"}, "x"); err == nil {
		t.Fatal("unsupported class must fail")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer srv.Close()
	if _, err := (Client{}).Chat(context.Background(), Spec{Class: "llamacpp", URL: srv.URL}, "x"); err == nil {
		t.Fatal("empty choices must fail")
	}
}

func TestSupported(t *testing.T) {
	for c, want := range map[string]bool{"openai": true, "ollama": true, "llamacpp": true, "cloudflare": true, "kaggle": false, "claude": false} {
		if Supported(c) != want {
			t.Errorf("Supported(%q) != %v", c, want)
		}
	}
}
