package stats

import (
	"strings"
	"testing"

	"github.com/demicloud/quartermaster/internal/dlog"
)

func boolPtr(b bool) *bool { return &b }

func sampleEvents() []dlog.Event {
	return []dlog.Event{
		{TS: 1, Tier: "local", CWD: "proj-a", Tin: 100, Tout: 50, Secs: 1.5},
		{TS: 2, Tier: "gemini", CWD: "proj-a", Tin: 200, Tout: 100},
		{TS: 3, Tier: "groq", CWD: "proj-b", OK: boolPtr(false), Tin: 300, Tout: 150},
		{TS: 4, Tier: "cloudflare", CWD: "proj-b", Tin: 400, Tout: 200},
		{TS: 5, Tier: "claude-sub", CWD: "proj-a", Tin: 5000, Tout: 2500},
		{TS: 6, Tier: "free-ask", Skipped: "cooldown"},
		{TS: 7, Tier: "free-ask", Escalated: true},
		{TS: 8, Tier: "kaggle", CWD: "proj-c", Tin: 10, Tout: 5},
	}
}

const note = `note: 'processed' = work a Claude tier would otherwise have read/written; it is an upper bound on savings,
since Claude still reads each result. Main-session tokens are not logged here.`

const tierTable = `tier          calls  fail    tok in   tok out
claude-sub        1     0      5000      2500
cloudflare        1     0       400       200
gemini            1     0       200       100
groq              1     1       300       150
kaggle            1     0        10         5
local             1     0       100        50`

const projectTable = `project               local     gemini       groq cloudflare claude-sub     kaggle
proj-a                    1          1          0          0          1          0
proj-b                    0          0          1          1          0          0
proj-c                    0          0          0          0          0          1`

const freeAskLine = `free-ask: 1 cooldown skips, 1 full escalations to Haiku`

const totals = `processed off-Claude: 1,500 tokens (local 150, free 1,350)
Claude subagents:     7,500 tokens`

func TestRender(t *testing.T) {
	tests := []struct {
		name      string
		ev        []dlog.Event
		byProject bool
		want      string
	}{
		{
			name:      "no project table",
			ev:        sampleEvents(),
			byProject: false,
			want: tierTable + "\n" +
				"\n" + freeAskLine + "\n" +
				"\n" + totals + "\n" +
				note + "\n",
		},
		{
			name:      "with project table",
			ev:        sampleEvents(),
			byProject: true,
			want: tierTable + "\n" +
				"\n" + projectTable + "\n" +
				"\n" + freeAskLine + "\n" +
				"\n" + totals + "\n" +
				note + "\n",
		},
		{
			name:      "unused tiers",
			ev:        []dlog.Event{{TS: 1, Tier: "local", Tin: 10, Tout: 5}},
			byProject: false,
			want: `tier          calls  fail    tok in   tok out
local             1     0        10         5
gemini            0   (unused in this window)
groq              0   (unused in this window)
cloudflare        0   (unused in this window)
kaggle            0   (unused in this window)

processed off-Claude: 15 tokens (local 15, free 0)
Claude subagents:     0 tokens
` + note + "\n",
		},
		{
			name:      "empty cwd becomes ? and ties sort by name",
			ev:        []dlog.Event{{TS: 1, Tier: "local", CWD: "zeta"}, {TS: 2, Tier: "local", CWD: "alpha"}, {TS: 3, Tier: "local"}},
			byProject: true,
			want: `tier          calls  fail    tok in   tok out
local             3     0         0         0
gemini            0   (unused in this window)
groq              0   (unused in this window)
cloudflare        0   (unused in this window)
kaggle            0   (unused in this window)

project               local     gemini       groq cloudflare claude-sub     kaggle
?                         1          0          0          0          0          0
alpha                     1          0          0          0          0          0
zeta                      1          0          0          0          0          0

processed off-Claude: 0 tokens (local 0, free 0)
Claude subagents:     0 tokens
` + note + "\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var sb strings.Builder
			Render(&sb, tc.ev, tc.byProject)
			if sb.String() != tc.want {
				t.Fatalf("Render output mismatch.\ngot:\n%swant:\n%s", sb.String(), tc.want)
			}
		})
	}
}

func TestThousands(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{7, "7"},
		{999, "999"},
		{1000, "1,000"},
		{1234, "1,234"},
		{1234567, "1,234,567"},
		{1000000, "1,000,000"},
		{-5, "-5"},
		{-1234567, "-1,234,567"},
	}
	for _, tc := range tests {
		t.Run("in="+tc.want, func(t *testing.T) {
			if got := thousands(tc.in); got != tc.want {
				t.Fatalf("thousands(%d) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
