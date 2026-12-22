// Package sanitize strips terminal control sequences from untrusted text.
package sanitize

import (
	"regexp"
	"strings"
)

var seq = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?|\x1b[P^_X][^\x1b]*(?:\x1b\\)?|\x1b[@-Z\\-_]`)

// Text removes ANSI/OSC escape sequences and other control characters
// (including C1, carriage return and bidi overrides) but keeps \n and \t.
func Text(s string) string {
	s = seq.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return -1
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}
