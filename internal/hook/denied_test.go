package hook

import "testing"

func TestDenied(t *testing.T) {
	for _, c := range []struct{ reason, want string }{
		{"[Destructive or Unwanted Actions]", "Destructive or Unwanted Actions"},
		{"[Data Exfiltration] curl to example.com", "Data Exfiltration"},
		{"Auto mode could not evaluate this action and is blocking it for safety", "no verdict"},
		{"Classifier unavailable", "no verdict"},
		{"rm -rf /tmp/x was refused", "other"},
		{"[]", "other"},
		{"", "other"},
	} {
		e := Denied(Input{ToolName: "Bash", Reason: c.reason, ToolInput: map[string]any{"command": "secret"}})
		if e.Rule != c.want || e.Tool != "Bash" || e.Cmd != "" || e.Err != "" {
			t.Errorf("%q: %+v, want rule %q", c.reason, e, c.want)
		}
	}
}
