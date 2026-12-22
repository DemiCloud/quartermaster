package hook

import (
	"regexp"
	"strings"

	"github.com/demicloud/quartermaster/internal/dlog"
)

var kaggleRe = regexp.MustCompile(`(^|[;&|]\s*)kaggle\s`)

// base returns the last non-empty element of p.
func base(p string) string {
	for {
		t := strings.TrimRight(p, "/")
		if t == p {
			break
		}
		p = t
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asFloat(v any) float64 {
	f, _ := v.(float64)
	return f
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

// Record appends a delegation-log event for the given hook Input to logPath.
// Agent tool calls record a claude-sub event; Bash calls running kaggle
// record a kaggle event. Anything else is a no-op.
func Record(in Input, logPath string) error {
	switch in.ToolName {
	case "Agent":
		tr := asMap(in.ToolResponse)
		usage := asMap(tr["usage"])
		tin := int64(asFloat(usage["input_tokens"]) +
			asFloat(usage["cache_read_input_tokens"]) +
			asFloat(usage["cache_creation_input_tokens"]))
		tout := int64(asFloat(usage["output_tokens"]))
		total := int64(asFloat(tr["totalTokens"]))
		if total == 0 {
			total = tin + tout
		}
		model := ""
		sub := ""
		if in.ToolInput != nil {
			model = asString(in.ToolInput["model"])
			sub = asString(in.ToolInput["subagent_type"])
		}
		if model == "" {
			model = sub
		}
		if model == "" {
			model = "inherit"
		}
		ok := true
		return dlog.Append(logPath, dlog.Event{
			Tier:    "claude-sub",
			Model:   model,
			Agent:   sub,
			AgentID: asString(tr["agentId"]),
			OK:      &ok,
			Tin:     tin,
			Tout:    tout,
			Total:   total,
			CWD:     base(in.CWD),
		})
	case "Bash":
		cmd := ""
		if in.ToolInput != nil {
			cmd = asString(in.ToolInput["command"])
		}
		if !kaggleRe.MatchString(cmd) {
			return nil
		}
		words := strings.Fields(cmd)
		var after []string
		for i, w := range words {
			if w == "kaggle" {
				after = words[i+1:]
				break
			}
		}
		if len(after) > 2 {
			after = after[:2]
		}
		ok := true
		return dlog.Append(logPath, dlog.Event{
			Tier: "kaggle",
			OK:   &ok,
			Cmd:  strings.Join(after, " "),
			CWD:  base(in.CWD),
		})
	}
	return nil
}
