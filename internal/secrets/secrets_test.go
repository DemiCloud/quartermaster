package secrets

import (
	"reflect"
	"strings"
	"testing"
)

func TestScan(t *testing.T) {
	rep := func(s string, n int) string { return strings.Repeat(s, n) }
	for _, tc := range []struct {
		name string
		in   string
		want []string
	}{
		{"clean prose", "Refactor the parser so it handles empty input.", []string{}},
		{"short assignment", "token = abc", []string{}},
		{"private key", "-----BEGIN RSA PRIVATE KEY-----\nMIIE", []string{"private key"}},
		{"openssh key", "-----BEGIN OPENSSH PRIVATE KEY-----", []string{"private key"}},
		{"aws key", "id AKIAABCDEFGHIJKLMNOP here", []string{"AWS access key"}},
		{"github token", "ghp_" + rep("a1", 20), []string{"GitHub token"}},
		{"slack token", "xoxb-1234567890-abcdefghij", []string{"Slack token"}},
		{"google key", "AIza" + rep("A", 35), []string{"Google API key"}},
		{"anthropic key", "sk-ant-api03-" + rep("x", 30), []string{"Anthropic API key"}},
		{"stripe key", "sk_live_" + rep("a", 24), []string{"API secret key"}},
		{"openai key", "sk-" + rep("a", 40), []string{"OpenAI-style key"}},
		{"jwt", "eyJhbGciOiJIUzI1.eyJzdWIiOiIxMjM0.abcdefghijk", []string{"JWT"}},
		{"url creds", "postgres://alice:hunter22@db.example.com/app", []string{"credentials in URL"}},
		{"env assignment", "API_KEY=" + rep("a", 20), []string{"secret assignment"}},
		{"json assignment", `"client_secret": "` + rep("Zz9", 8) + `"`, []string{"secret assignment"}},
		{"two kinds sorted", "AKIAABCDEFGHIJKLMNOP\n-----BEGIN PRIVATE KEY-----", []string{"AWS access key", "private key"}},
		{"url without creds", "https://example.com/path@x", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Scan(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Scan = %v, want %v", got, tc.want)
			}
		})
	}
}
