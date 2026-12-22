package policy

import "testing"

func TestIsLoopback(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"http://localhost:11434", true},
		{"http://127.0.0.1:8080/v1", true},
		{"http://127.1.2.3", true},
		{"http://[::1]:9000", true},
		{"https://api.example.com/v1", false},
		{"http://192.0.2.10:8080", false},
		{"http://localhost.example.com", false},
		{"", false},
		{"::not a url", false},
	} {
		if got := IsLoopback(tc.url); got != tc.want {
			t.Errorf("IsLoopback(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestWarnings(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    Policy
		want int
	}{
		{"defaults are clean", Default(), 0},
		{"remote not public_only", Policy{Backends: []Backend{{Name: "r", Class: "openai", URL: "https://api.example.com"}}}, 1},
		{"remote public_only", Policy{Backends: []Backend{{Name: "r", Class: "openai", URL: "https://api.example.com", PublicOnly: true}}}, 0},
		{"loopback", Policy{Backends: []Backend{{Name: "l", Class: "ollama", URL: "http://localhost:11434"}}}, 0},
		{"cloudflare no url", Policy{Backends: []Backend{{Name: "c", Class: "cloudflare"}}}, 1},
		{"claude class", Policy{Backends: []Backend{{Name: "h", Class: "claude"}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.p.Warnings(); len(got) != tc.want {
				t.Fatalf("got %v, want %d warnings", got, tc.want)
			}
		})
	}
}
