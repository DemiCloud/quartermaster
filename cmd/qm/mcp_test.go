package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func mcpRun(t *testing.T, d dispatcher, lines ...string) []map[string]any {
	t.Helper()
	s := mcpServer{d: func() (dispatcher, error) { return d, nil }}
	var out bytes.Buffer
	if err := s.serve(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad reply %q: %v", l, err)
		}
		res = append(res, m)
	}
	return res
}

func toolText(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	r := m["result"].(map[string]any)
	c := r["content"].([]any)[0].(map[string]any)
	return c["text"].(string), r["isError"].(bool)
}

func TestMCPProtocolAndDelegate(t *testing.T) {
	var hits, pubHits int
	srv := fakeServer(t, 200, "answer", &hits)
	pub := fakeServer(t, 200, "from-public", &pubHits)
	d := newDispatcher(t, be("pub", "llamacpp", pub.URL, true)+be("a", "llamacpp", srv.URL, false)+
		"[[tier]]\nname = \"one\"\nbackends = [\"pub\", \"a\"]\n")

	tests := []struct {
		name    string
		line    string
		want    string
		isErr   bool
		errCode float64
	}{
		{"private by default skips public-only", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"hi"}}}`, "answer", false, 0},
		{"private=false allows public-only", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"hi","private":false}}}`, "from-public", false, 0},
		{"missing prompt is a tool error", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"delegate","arguments":{}}}`, "prompt is required", true, 0},
		{"unknown tier is a tool error", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"hi","tier":"nope"}}}`, `no tier "nope"`, true, 0},
		{"unknown tool is a protocol error", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"x","arguments":{}}}`, "", false, -32602},
		{"unknown method", `{"jsonrpc":"2.0","id":6,"method":"nope"}`, "", false, -32601},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mcpRun(t, d, tc.line)
			if len(got) != 1 {
				t.Fatalf("replies = %d", len(got))
			}
			if tc.errCode != 0 {
				if e, _ := got[0]["error"].(map[string]any); e == nil || e["code"].(float64) != tc.errCode {
					t.Fatalf("reply = %v", got[0])
				}
				return
			}
			text, isErr := toolText(t, got[0])
			if !strings.Contains(text, tc.want) || isErr != tc.isErr {
				t.Fatalf("text=%q isErr=%v", text, isErr)
			}
		})
	}
}

func TestMCPHandshakeAndList(t *testing.T) {
	d := newDispatcher(t, "")
	got := mcpRun(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`not json`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if len(got) != 3 { // notification gets no reply; garbage gets a parse error
		t.Fatalf("replies = %d: %v", len(got), got)
	}
	if got[0]["result"].(map[string]any)["protocolVersion"] == "" {
		t.Fatal("no protocol version")
	}
	if e := got[1]["error"].(map[string]any); e["code"].(float64) != -32700 {
		t.Fatalf("parse error = %v", e)
	}
	tools := got[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["name"] != "delegate" || tools[1].(map[string]any)["name"] != "delegate_outcome" {
		t.Fatalf("tools = %v", tools)
	}
}

func TestMCPOutcomeRoundTrip(t *testing.T) {
	var hits int
	srv := fakeServer(t, 200, "answer", &hits)
	d := newDispatcher(t, be("a", "llamacpp", srv.URL, false)+"[[tier]]\nname = \"one\"\nbackends = [\"a\"]\n")
	got := mcpRun(t, d, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"hi"}}}`)
	blocks := got[0]["result"].(map[string]any)["content"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("want answer plus id block, got %v", blocks)
	}
	idText := blocks[1].(map[string]any)["text"].(string)
	id := strings.TrimPrefix(idText, "delegation id: ")
	if id == idText || id == "" {
		t.Fatalf("id block = %q", idText)
	}
	call := func(id, outcome string) bool {
		_, isErr := toolText(t, mcpRun(t, d, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delegate_outcome","arguments":{"id":"`+id+`","outcome":"`+outcome+`"}}}`)[0])
		return isErr
	}
	if call(id, "accepted") || !call("nope", "accepted") || !call(id, "meh") {
		t.Fatal("outcome validation wrong")
	}
}
