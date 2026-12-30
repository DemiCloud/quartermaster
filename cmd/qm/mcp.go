package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/version"
)

const mcpProtocol = "2025-06-18"

const delegateDesc = "Run a prompt down the qm tier ladder (local model, free APIs, cheaper Claude) and return the first answer. " +
	"Set private=false only when the prompt holds no secrets or personal data; the default skips public-only backends. " +
	"Pass class (short label like read, summarize, code-small) so qm stats can break results down by task type. " +
	"Pass sup (your own short model name, e.g. opus or sonnet) so qm stats can break results down by supervisor. " +
	"Independent prompts may be delegated in parallel, several calls in one response. " +
	"The result's second block is a delegation id: after using the answer, call delegate_outcome with it."

const outcomeDesc = "After using a delegate result, report how it turned out: accepted (used as is), reworked (needed fixing) or rejected (discarded). " +
	"qm stats uses this to measure each tier."

type rpcReq struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type mcpServer struct {
	d func() (dispatcher, error) // built per call so policy edits apply without a restart
}

func runMCP(args []string, in io.Reader, out, errw io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(errw, "qm mcp - serve the delegate tool over MCP stdio")
		fmt.Fprintln(errw, "usage: qm mcp")
		if args[0] == "-h" || args[0] == "--help" {
			return 0
		}
		return 2
	}
	s := mcpServer{d: defaultDispatcher}
	if err := s.serve(in, out); err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	return 0
}

// serve reads newline-delimited JSON-RPC until EOF. Tool calls run
// concurrently, so replies may come out of request order.
func (s mcpServer) serve(in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var (
		mu      sync.Mutex // guards enc, werr and running
		wg      sync.WaitGroup
		werr    error
		running = map[string]context.CancelFunc{} // by request id
	)
	enc := json.NewEncoder(out)
	send := func(r rpcResp) {
		mu.Lock()
		defer mu.Unlock()
		if err := enc.Encode(r); err != nil && werr == nil {
			werr = err
		}
	}
	failed := func() error {
		mu.Lock()
		defer mu.Unlock()
		return werr
	}
	for sc.Scan() && failed() == nil {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal(line, &req); err != nil {
			send(rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "parse error"}})
			continue
		}
		if len(req.ID) == 0 { // notification: no reply
			if req.Method == "notifications/cancelled" {
				var p struct {
					ID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(req.Params, &p) == nil {
					mu.Lock()
					if cancel := running[string(p.ID)]; cancel != nil {
						cancel()
					}
					mu.Unlock()
				}
			}
			continue
		}
		if req.Method != "tools/call" {
			send(s.handle(context.Background(), req))
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		key := string(req.ID)
		mu.Lock()
		running[key] = cancel
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.handle(ctx, req)
			mu.Lock()
			delete(running, key)
			mu.Unlock()
			cancel()
			send(r)
		}()
	}
	wg.Wait()
	if werr != nil {
		return werr
	}
	return sc.Err()
}

func (s mcpServer) handle(ctx context.Context, req rpcReq) rpcResp {
	r := rpcResp{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		r.Result = map[string]any{
			"protocolVersion": mcpProtocol,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "qm", "version": version.Print()},
		}
	case "ping":
		r.Result = map[string]any{}
	case "tools/list":
		r.Result = map[string]any{"tools": []any{map[string]any{
			"name":        "delegate",
			"description": delegateDesc,
			// Claude Code runs calls in parallel only for read-only tools.
			"annotations": map[string]any{"readOnlyHint": true},
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":  map[string]any{"type": "string", "description": "the full prompt"},
					"tier":    map[string]any{"type": "string", "description": "only this tier"},
					"private": map[string]any{"type": "boolean", "description": "skip public-only backends (default true)"},
					"class":   map[string]any{"type": "string", "description": "task class to log, e.g. read or code-small"},
					"sup":     map[string]any{"type": "string", "description": "your own short model name, e.g. opus or sonnet"},
				},
				"required": []string{"prompt"},
			},
		}, map[string]any{
			"name":        "delegate_outcome",
			"description": outcomeDesc,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":      map[string]any{"type": "string", "description": "the delegation id returned by delegate"},
					"outcome": map[string]any{"type": "string", "enum": []string{dlog.Accepted, dlog.Reworked, dlog.Rejected}},
				},
				"required": []string{"id", "outcome"},
			},
		}}}
	case "tools/call":
		r.Result, r.Error = s.call(ctx, req.Params)
	default:
		r.Error = &rpcErr{-32601, "method not found: " + req.Method}
	}
	return r
}

func (s mcpServer) call(ctx context.Context, params json.RawMessage) (any, *rpcErr) {
	var p struct {
		Name string `json:"name"`
		Args struct {
			Prompt  string `json:"prompt"`
			Tier    string `json:"tier"`
			Private *bool  `json:"private"`
			Class   string `json:"class"`
			Sup     string `json:"sup"`
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcErr{-32602, "invalid params"}
	}
	if p.Name != "delegate" && p.Name != "delegate_outcome" {
		return nil, &rpcErr{-32602, "unknown tool: " + p.Name}
	}
	if p.Name == "delegate" && p.Args.Prompt == "" {
		return toolResult("prompt is required", true), nil
	}
	d, err := s.d()
	if err != nil {
		return toolResult(err.Error(), true), nil
	}
	if p.Name == "delegate_outcome" {
		if err := recordOutcome(d.logPath, p.Args.ID, p.Args.Outcome); err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult("recorded", false), nil
	}
	private := p.Args.Private == nil || *p.Args.Private
	var diag bytes.Buffer
	text, id, err := d.exec(ctx, p.Args.Prompt, delegateOpts{Tier: p.Args.Tier, Private: private, Class: p.Args.Class, Sup: p.Args.Sup}, &diag)
	if err != nil {
		return toolResult(diag.String()+"qm: "+err.Error(), true), nil
	}
	return toolResult(text, false, "delegation id: "+id), nil
}

// toolResult builds a text result; extra strings become further text blocks.
func toolResult(text string, isErr bool, extra ...string) map[string]any {
	content := []any{map[string]any{"type": "text", "text": text}}
	for _, x := range extra {
		content = append(content, map[string]any{"type": "text", "text": x})
	}
	return map[string]any{"content": content, "isError": isErr}
}
