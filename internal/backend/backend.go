// Package backend calls model backends. One OpenAI-compatible chat client
// serves the openai, ollama, llamacpp and cloudflare classes. It imports no
// other internal package: the caller resolves credentials and passes them in.
package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/DemiCloud/DemiBase/httpclient"
)

// Spec describes one call target. Key is an already-resolved secret (may be
// empty for local servers); Account is the Cloudflare account ID.
type Spec struct {
	Class   string
	URL     string
	Model   string
	Key     string
	Account string
}

// Result is a completed chat call.
type Result struct {
	Text string
	Tin  int64
	Tout int64
	Secs float64
}

// Client performs calls; HTTP may be replaced in tests.
type Client struct {
	HTTP *http.Client
}

// Supported reports whether Chat can serve the class.
func Supported(class string) bool {
	switch class {
	case "openai", "ollama", "llamacpp", "cloudflare":
		return true
	}
	return false
}

// endpoint returns the chat-completions URL for the spec.
func endpoint(s Spec) (string, error) {
	switch s.Class {
	case "openai":
		return strings.TrimRight(s.URL, "/") + "/chat/completions", nil
	case "ollama", "llamacpp":
		return strings.TrimRight(s.URL, "/") + "/v1/chat/completions", nil
	case "cloudflare":
		if s.Account == "" {
			return "", errors.New("backend: cloudflare needs an account id")
		}
		base := s.URL
		if base == "" {
			base = "https://api.cloudflare.com"
		}
		return strings.TrimRight(base, "/") + "/client/v4/accounts/" + s.Account + "/ai/v1/chat/completions", nil
	}
	return "", fmt.Errorf("backend: class %q has no adapter yet", s.Class)
}

// Chat sends one user prompt and returns the reply. Errors never include the
// key; the response body is truncated and has the key redacted.
func (c Client) Chat(ctx context.Context, s Spec, prompt string) (Result, error) {
	url, err := endpoint(s)
	if err != nil {
		return Result{}, err
	}
	body, _ := json.Marshal(map[string]any{
		"model":    s.Model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
		"stream":   false,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Result{}, errors.New("backend: bad url")
	}
	req.Header.Set("Content-Type", "application/json")
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	hc := c.HTTP
	if hc == nil {
		hc = httpclient.New(5 * time.Minute)
	}
	start := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		return Result{}, errors.New("backend: request failed: " + redact(err.Error(), s.Key))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Result{}, errors.New("backend: read failed")
	}
	if resp.StatusCode/100 != 2 {
		msg := redact(strings.TrimSpace(string(raw)), s.Key)
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		return Result{}, &HTTPError{Status: resp.StatusCode, Msg: msg}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return Result{}, errors.New("backend: unexpected response shape")
	}
	return Result{
		Text: out.Choices[0].Message.Content,
		Tin:  out.Usage.Prompt,
		Tout: out.Usage.Completion,
		Secs: time.Since(start).Seconds(),
	}, nil
}

// HTTPError is a non-2xx reply. Rate limits (429) are worth skipping, not retrying.
type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("backend: http %d: %s", e.Status, e.Msg) }

// RateLimited reports a 429.
func (e *HTTPError) RateLimited() bool { return e.Status == http.StatusTooManyRequests }

func redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "***")
}
