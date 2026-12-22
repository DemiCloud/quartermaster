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

var testOpts = Options{Order: []string{"local", "gemini", "groq", "cloudflare", "kaggle"}}

const note = `note: 'processed' counts every token an off-Claude tier read and wrote; 'net offload' is read minus the result tokens
Claude reads back, over answered calls not reported rejected.`

const tierTable = `tier          calls  fail    tok in   tok out
claude-sub        1     0      5000      2500
cloudflare        1     0       400       200
gemini            1     0       200       100
groq              1     1       300       150
kaggle            1     0        10         5
local             1     0       100        50`

const perCall = `per call       avg in  avg out    avg s   p95 s  fail%   acc   rew   rej
claude-sub       5000     2500      0.0       -      0     0     0     0
cloudflare        400      200      0.0       -      0     0     0     0
gemini            200      100      0.0       -      0     0     0     0
groq                -        -        -       -    100     0     0     0
kaggle             10        5      0.0       -      0     0     0     0
local             100       50      1.5     1.5      0     0     0     0`

const projectTable = `project               local     gemini       groq cloudflare     kaggle claude-sub
proj-a                    1          1          0          0          0          1
proj-b                    0          0          1          1          0          0
proj-c                    0          0          0          0          1          0`

const freeAskLine = `free-ask: 1 skipped (cooldown 1), 1 escalated`

const totals = `processed off-Claude: 1,515 tokens
net offload:          355 tokens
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
				"\n" + perCall + "\n" +
				"\n" + freeAskLine + "\n" +
				"\n" + totals + "\n" +
				note + "\n",
		},
		{
			name:      "with project table",
			ev:        sampleEvents(),
			byProject: true,
			want: tierTable + "\n" +
				"\n" + perCall + "\n" +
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

per call       avg in  avg out    avg s   p95 s  fail%   acc   rew   rej
local              10        5      0.0       -      0     0     0     0

processed off-Claude: 15 tokens
net offload:          5 tokens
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

per call       avg in  avg out    avg s   p95 s  fail%   acc   rew   rej
local               0        0      0.0       -      0     0     0     0

project               local     gemini       groq cloudflare     kaggle
?                         1          0          0          0          0
alpha                     1          0          0          0          0
zeta                      1          0          0          0          0

processed off-Claude: 0 tokens
net offload:          0 tokens
Claude subagents:     0 tokens
` + note + "\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var sb strings.Builder
			Render(&sb, tc.ev, tc.byProject, testOpts)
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

func TestRenderOutcomesSkipsAndNet(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", Agent: "q", Skipped: "public_only", ID: "r1"},
		{TS: 2, Tier: "local", Agent: "q", Skipped: "credential", ID: "r1"},
		{TS: 3, Tier: "local", Agent: "q", ID: "r1", Tin: 1000, Tout: 100, Secs: 2},
		{TS: 4, Tier: "local", ID: "r2", Tin: 500, Tout: 50},
		{TS: 5, Tier: "local", ID: "r3", Tin: 700, Tout: 70},
		{TS: 6, Tier: "gemini", ID: "r4", OK: boolPtr(false)},
		{TS: 7, Tier: "gemini", ID: "r4", Escalated: true},
		{TS: 8, ID: "r1", Outcome: dlog.Accepted},
		{TS: 9, ID: "r2", Outcome: dlog.Rejected},
		{TS: 10, ID: "r2", Outcome: dlog.Reworked}, // last report wins
		{TS: 11, ID: "r3", Outcome: dlog.Rejected},
	}
	var sb strings.Builder
	Render(&sb, ev, false, Options{Order: []string{"local", "gemini"}})
	got := sb.String()
	for _, want := range []string{
		"local             3     0      2200       220\n",
		"gemini            1     1         0         0\n",
		"local             733       73      0.7     2.0      0     1     1     1\n",
		"gemini              -        -        -       -    100     0     0     0\n",
		"gemini: 1 escalated\n",
		"local: 2 skipped (credential 1, public_only 1)\n",
		"delegations: 4, 1 fell through the whole ladder (25%)\n",
		"outcomes: 3 of 4 delegations rated (75%)\n",
		"net offload:          1,350 tokens\n", // r3 rejected; r1 900 + r2 450
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestRenderVerified(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", ID: "r1", Tin: 10, Tout: 5},
		{TS: 2, Tier: "local", ID: "r2", Tin: 10, Tout: 5},
		{TS: 3, Tier: "local", ID: "r3", Tin: 10, Tout: 5},
		{TS: 4, ID: "r1", Outcome: dlog.Accepted, Verified: boolPtr(true)},
		{TS: 5, ID: "r2", Outcome: dlog.Rejected, Verified: boolPtr(false)},
		{TS: 6, ID: "r3", Outcome: dlog.Accepted, Verified: boolPtr(true)},
		{TS: 7, ID: "r3", Outcome: dlog.Reworked}, // last report has no check
	}
	var sb strings.Builder
	Render(&sb, ev, false, Options{Order: []string{"local"}})
	want := "verified: 2 of 3 rated checked by qm (1 passed, 1 failed)\n"
	if !strings.Contains(sb.String(), want) {
		t.Errorf("missing %q in:\n%s", want, sb.String())
	}

	sb.Reset()
	Render(&sb, ev[:3], false, Options{Order: []string{"local"}})
	if strings.Contains(sb.String(), "verified:") {
		t.Errorf("verified line shown with no checks:\n%s", sb.String())
	}
}

func TestRenderClassTable(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", ID: "r1", Class: "read", Tin: 10, Tout: 5},
		{TS: 2, Tier: "local", ID: "r2", Class: "read", Tin: 10, Tout: 5},
		{TS: 3, Tier: "local", ID: "r3", Class: "code-small", Tin: 10, Tout: 5},
		{TS: 4, Tier: "local", ID: "r4", Tin: 10, Tout: 5},
		{TS: 5, ID: "r1", Outcome: dlog.Accepted},
		{TS: 6, ID: "r2", Outcome: dlog.Rejected},
		{TS: 7, ID: "r3", Outcome: dlog.Reworked},
	}
	var sb strings.Builder
	Render(&sb, ev, false, Options{Order: []string{"local"}})
	want := "class           runs   acc   rew   rej\n" +
		"-                  1     0     0     0\n" +
		"code-small         1     0     1     0\n" +
		"read               2     1     0     1\n"
	if !strings.Contains(sb.String(), want) {
		t.Fatalf("class table missing:\n%s", sb.String())
	}
	sb.Reset()
	Render(&sb, ev[3:4], false, Options{Order: []string{"local"}})
	if strings.Contains(sb.String(), "class ") {
		t.Fatalf("class table shown with no classes:\n%s", sb.String())
	}
}

func TestRenderSupTable(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", ID: "r1", Sup: "opus", Tin: 10, Tout: 5},
		{TS: 2, Tier: "local", ID: "r2", Sup: "sonnet", Tin: 10, Tout: 5},
		{TS: 3, Tier: "local", ID: "r3", Sup: "sonnet", Tin: 10, Tout: 5},
		{TS: 4, ID: "r1", Outcome: dlog.Accepted},
		{TS: 5, ID: "r2", Outcome: dlog.Rejected},
	}
	var sb strings.Builder
	Render(&sb, ev, false, Options{Order: []string{"local"}})
	want := "sup             runs   acc   rew   rej\n" +
		"opus               1     1     0     0\n" +
		"sonnet             2     0     0     1\n"
	if !strings.Contains(sb.String(), want) {
		t.Fatalf("sup table missing:\n%s", sb.String())
	}
}

func TestRenderHookEvents(t *testing.T) {
	ev := append(sampleEvents(),
		dlog.Event{TS: 9, Hook: "pretool-bash", Verdict: dlog.Deny},
		dlog.Event{TS: 10, Hook: "pretool-bash", Verdict: dlog.Deny},
		dlog.Event{TS: 11, Hook: "pretool-bash", Verdict: dlog.Error, Err: "parse input: EOF"},
		dlog.Event{TS: 12, Hook: "posttool", Verdict: dlog.Error, Err: "record: x"},
		dlog.Event{TS: 13, Hook: "pretool-bash", Verdict: dlog.Bypass},
	)
	var b strings.Builder
	Render(&b, ev, false, testOpts)
	got := b.String()
	if !strings.Contains(got, "hook            denied  would bypassed  errors\nposttool             0      0        0       1\npretool-bash         2      0        1       1\n") {
		t.Fatalf("hook table missing:\n%s", got)
	}
	if !strings.Contains(got, tierTable) {
		t.Fatalf("hook events leaked into tier table:\n%s", got)
	}
}

func TestRenderCostAndSavings(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", ID: "a", Tin: 1_000_000, Tout: 100_000},
		{TS: 2, Tier: "cheap", ID: "b", Tin: 1_000_000, Tout: 100_000},
		{TS: 3, Tier: "cheap", ID: "c", Tin: 1_000_000, Tout: 100_000},
		{TS: 4, ID: "c", Outcome: dlog.Rejected}, // rejected work saved nothing
	}
	opt := Options{
		Order:    []string{"local", "cheap", "sonnet"},
		Claude:   []string{"sonnet"},
		Baseline: "sonnet",
		Prices: map[string]Price{
			"cheap":  {In: 0.5, Out: 1.5},
			"sonnet": {In: 3, Out: 15},
		},
	}
	var b strings.Builder
	Render(&b, ev, false, opt)
	got := b.String()
	// cheap pays 0.65 twice; local is unpriced (free). Saved: a 4.5, b 4.5-0.65.
	for _, want := range []string{
		"cost               USD\ncheap           1.3000\ntotal           1.3000\n",
		"saved vs sonnet: $8.3500\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	var none strings.Builder
	Render(&none, ev, false, Options{Order: opt.Order})
	if strings.Contains(none.String(), "USD") {
		t.Errorf("cost table shown without prices:\n%s", none.String())
	}
}

func TestSavingsIgnoreCallsWithoutOutput(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "local", ID: "a", Tin: 1_000_000, Tout: 100_000},
		{TS: 2, Tier: "embed", ID: "b", Tin: 5_000_000}, // embedding: no output
	}
	opt := Options{
		Order:    []string{"local", "embed"},
		Baseline: "ref",
		Prices:   map[string]Price{"ref": {In: 1, Out: 5}},
	}
	var b strings.Builder
	Render(&b, ev, false, opt)
	got := b.String()
	// only the local call counts: 1*1 + 0.1*5 = 1.5
	for _, want := range []string{"saved vs ref: $1.5000\n", "net offload:          900,000 tokens\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestRenderClaudeUsage(t *testing.T) {
	ev := []dlog.Event{{TS: 1, Tier: "local", ID: "a", Tin: 1_000_000, Tout: 100_000}}
	opt := Options{Order: []string{"local"}, Usage: []ModelUse{
		{Model: "claude-sonnet-5-5", Msgs: 2, In: 100_000, CacheWrite: 0, CacheRead: 5_000, Out: 0},
		{Model: "claude-haiku-5-5", Sub: true, Msgs: 1, In: 0, Out: 0},
	}}
	var b strings.Builder
	Render(&b, ev, false, opt)
	got := b.String()
	// net offload 900,000 vs 100,000 fresh => 90.0%
	for _, want := range []string{"claude usage", "main sonnet-5-5", "sub  haiku-5-5", "off-Claude share of fresh tokens: 90.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	b.Reset()
	Render(&b, ev, false, Options{Order: []string{"local"}})
	if strings.Contains(b.String(), "claude usage") {
		t.Errorf("usage section shown without data:\n%s", b.String())
	}
}

func TestRenderRuleCounts(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Hook: "pretool-bash", Verdict: dlog.Deny, Rule: "builtin-read"},
		{TS: 2, Hook: "pretool-bash", Verdict: dlog.Deny, Rule: "builtin-read"},
		{TS: 3, Hook: "pretool-file", Verdict: dlog.Would, Rule: "checkpoint-edit"},
	}
	var b strings.Builder
	Render(&b, ev, false, testOpts)
	if !strings.Contains(b.String(), "rules: builtin-read 2, checkpoint-edit 1\n") {
		t.Fatalf("rules line missing:\n%s", b.String())
	}
}

func TestRenderReworkSignal(t *testing.T) {
	ev := []dlog.Event{
		{TS: 1, Tier: "claude-sub", AgentID: "a1"},
		{TS: 2, Hook: "pretool-file", Verdict: dlog.Rework, Rule: "same-path", AgentID: "a1"},
		{TS: 3, Hook: "pretool-file", Verdict: dlog.Rework, Rule: "same-path", AgentID: "a1"},
		{TS: 4, Hook: "pretool-file", Verdict: dlog.Rework, Rule: "same-path", AgentID: "gone"},
	}
	var b strings.Builder
	Render(&b, ev, false, testOpts)
	got := b.String()
	if !strings.Contains(got, "inferred (weak): 3 same-path rework signals (main re-edited a subagent's file within 10m); 2 subagent runs, 1 matched to logged runs") {
		t.Fatalf("rework line missing:\n%s", got)
	}
	b.Reset()
	Render(&b, nil, false, testOpts)
	if strings.Contains(b.String(), "rework signals") {
		t.Errorf("rework line shown without signals:\n%s", b.String())
	}
}
