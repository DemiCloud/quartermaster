package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/DemiCloud/DemiGlass/ui"
)

func init() { ui.RegisterLanguage("markdown", highlightMarkdown, ".md", ".markdown") }

var (
	mdFence   = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	mdHeading = regexp.MustCompile(`^ {0,3}#{1,6}(\s|$)`)
	mdRule    = regexp.MustCompile(`^ {0,3}((-\s*){3,}|(\*\s*){3,}|(_\s*){3,})$`)
	mdMarker  = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s`)
	mdKey     = regexp.MustCompile(`^\s*[\w.-]+:`)
	// Code first: nothing inside backticks or a comment is read as anything else.
	mdInline = regexp.MustCompile("(``.+?``|`[^`]+`)|(<!--.*?(?:-->|$))|(\\[[^\\]]*\\])(\\([^)\\s]*\\))|(\\*\\*[^*]+\\*\\*|\\b__[^_]+__\\b)|(https?://[^\\s)>]+)")
)

// mdKinds is the colour of each group of mdInline.
var mdKinds = []ui.TokenKind{ui.TokenString, ui.TokenComment, ui.TokenKey, ui.TokenType, ui.TokenKeyword, ui.TokenType}

// highlightMarkdown colours Markdown, with YAML front matter and fenced code.
func highlightMarkdown(lines []string) [][]ui.Token {
	out := make([][]ui.Token, len(lines))
	front := len(lines) > 0 && lines[0] == "---"
	fence, comment := "", false
	for i, l := range lines {
		add := func(from, to int, k ui.TokenKind) {
			if to > from {
				out[i] = append(out[i], ui.Token{From: utf8.RuneCountInString(l[:from]), To: utf8.RuneCountInString(l[:to]), Kind: k})
			}
		}
		whole := func(k ui.TokenKind) { add(0, len(l), k) }
		start := 0
		switch {
		case front:
			if i > 0 && l == "---" {
				front = false
				whole(ui.TokenComment)
			} else if i == 0 {
				whole(ui.TokenComment)
			} else if m := mdKey.FindString(l); m != "" {
				add(0, len(m), ui.TokenKey)
			}
			continue
		case fence != "":
			// A fence closes on the same character, at least as long, alone.
			if t := strings.TrimSpace(l); strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
				whole(ui.TokenComment)
			} else {
				whole(ui.TokenString)
			}
			continue
		case comment:
			end := strings.Index(l, "-->")
			if end < 0 {
				whole(ui.TokenComment)
				continue
			}
			comment, start = false, end+3
			add(0, start, ui.TokenComment)
		case mdFence.MatchString(l):
			fence = mdFence.FindStringSubmatch(l)[1]
			whole(ui.TokenComment)
			continue
		case mdHeading.MatchString(l):
			whole(ui.TokenKeyword)
			continue
		case mdRule.MatchString(l), strings.HasPrefix(strings.TrimSpace(l), ">"):
			whole(ui.TokenComment)
			continue
		default:
			if m := mdMarker.FindStringSubmatchIndex(l); m != nil {
				add(m[2], m[3], ui.TokenNumber)
				start = m[1]
			}
		}
		for _, m := range mdInline.FindAllStringSubmatchIndex(l[start:], -1) {
			for g, k := range mdKinds {
				from, to := m[2*g+2], m[2*g+3]
				if from < 0 {
					continue
				}
				add(start+from, start+to, k)
				if k == ui.TokenComment && !strings.HasSuffix(l[start+from:start+to], "-->") {
					comment = true
				}
			}
		}
	}
	for i, l := range lines {
		out[i] = fillPlain(out[i], utf8.RuneCountInString(l))
	}
	return out
}

// fillPlain adds plain tokens over the gaps in a line of n runes. DemiGlass
// (v0.50.0) documents uncovered runes as drawn plain but does not draw them.
func fillPlain(spans []ui.Token, n int) []ui.Token {
	var out []ui.Token
	at := 0
	for _, s := range spans {
		if s.From > at {
			out = append(out, ui.Token{From: at, To: s.From, Kind: ui.TokenPlain})
		}
		out, at = append(out, s), s.To
	}
	if n > at {
		out = append(out, ui.Token{From: at, To: n, Kind: ui.TokenPlain})
	}
	return out
}
