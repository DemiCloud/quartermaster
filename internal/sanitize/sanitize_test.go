package sanitize

import "testing"

func TestText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain", "hello\nworld\tok", "hello\nworld\tok"},
		{"unicode kept", "héllo ✓", "héllo ✓"},
		{"csi color", "\x1b[31mred\x1b[0m", "red"},
		{"csi clear screen", "a\x1b[2J\x1b[Hb", "ab"},
		{"osc title bel", "x\x1b]0;evil\x07y", "xy"},
		{"osc hyperlink st", "\x1b]8;;http://example.com\x1b\\link\x1b]8;;\x1b\\", "link"},
		{"carriage return", "safe\rEVIL", "safeEVIL"},
		{"bell and nul", "a\x07b\x00c", "abc"},
		{"c1 csi", "a\u009b31mb", "a31mb"},
		{"bidi override", "a\u202eb", "ab"},
		{"lone esc", "a\x1bb", "ab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Text(tc.in); got != tc.want {
				t.Fatalf("Text(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
