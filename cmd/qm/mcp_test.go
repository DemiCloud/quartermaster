package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

// Two calls must be in flight at once: each server holds its answer until both
// have arrived. The tier is least-busy, so they land on different endpoints.
func TestMCPParallelCallsSpread(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	both := make(chan struct{})
	go func() { arrived.Wait(); close(both) }()
	var hits [2]atomic.Int32
	var conf string
	for i, name := range []string{"a", "b"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits[i].Add(1)
			arrived.Done()
			select {
			case <-both:
				fmt.Fprint(w, `{"choices":[{"message":{"content":"answer"}}]}`)
			case <-time.After(10 * time.Second):
				w.WriteHeader(500)
			}
		}))
		defer srv.Close()
		conf += be(name, "llamacpp", srv.URL, false)
	}
	d := newDispatcher(t, conf+"[[tier]]\nname = \"t\"\nspread = \"least-busy\"\nbackends = [\"a\", \"b\"]\n")
	got := mcpRun(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"one"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delegate","arguments":{"prompt":"two"}}}`)
	for _, r := range got {
		if text, isErr := toolText(t, r); isErr || !strings.Contains(text, "answer") {
			t.Fatalf("reply = %v", r)
		}
	}
	if len(got) != 2 || hits[0].Load() != 1 || hits[1].Load() != 1 {
		t.Fatalf("replies = %d, hits = %d/%d", len(got), hits[0].Load(), hits[1].Load())
	}
}

// A job waits for a busy endpoint instead of escalating, and a cancelled wait ends.
func TestDelegateWaitsForSlot(t *testing.T) {
	var hits int
	srv := fakeServer(t, 200, "answer", &hits)
	d := newDispatcher(t, be("a", "llamacpp", srv.URL, false)+"[[tier]]\nname = \"t\"\nbackends = [\"a\"]\n")
	_, release, err := d.acquire(context.Background(), d.pol.Backends, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*slotPoll)
	defer cancel()
	if _, err := d.run(ctx, "hi", delegateOpts{}, io.Discard); !errors.Is(err, context.DeadlineExceeded) || hits != 0 {
		t.Fatalf("err = %v, hits = %d", err, hits)
	}
	release()
	if text, err := d.run(context.Background(), "hi", delegateOpts{}, io.Discard); err != nil || text != "answer" {
		t.Fatalf("text = %q, err = %v", text, err)
	}
}
