package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/DemiCloud/DemiGlass/ui"
)

func TestHighlightMarkdown(t *testing.T) {
	names := map[ui.TokenKind]string{ui.TokenKeyword: "kw", ui.TokenType: "type", ui.TokenString: "str",
		ui.TokenNumber: "num", ui.TokenComment: "com", ui.TokenKey: "key"}
	for _, c := range []struct{ in, want string }{
		{"plain snake_case __ text", ""},
		{"## Title `x`", "kw:## Title `x`"},
		{"#hashtag", ""},
		{"- é `a` **b**", "num:- str:`a` kw:**b**"},
		{"12. see [docs](x.md)", "num:12. key:[docs] type:(x.md)"},
		{"at https://example.com/a now", "type:https://example.com/a"},
		{"> quoted", "com:> quoted"},
		{"---\nname: alice\n---\nbody: no", "com:---|key:name:|com:---|"},
		{"~~~~go\n# not a heading\n~~~\n~~~~\n# yes", "com:~~~~go|str:# not a heading|str:~~~|com:~~~~|kw:# yes"},
		{"a <!-- b\nc\nd --> `e`", "com:<!-- b|com:c|com:d --> str:`e`"},
	} {
		lines := strings.Split(c.in, "\n")
		var got []string
		for i, spans := range highlightMarkdown(lines) {
			r, parts := []rune(lines[i]), []string{}
			for _, s := range spans {
				parts = append(parts, fmt.Sprintf("%s:%s", names[s.Kind], strings.TrimSuffix(string(r[s.From:s.To]), " ")))
			}
			got = append(got, strings.Join(parts, " "))
		}
		if g := strings.Join(got, "|"); g != c.want {
			t.Errorf("%q = %q, want %q", c.in, g, c.want)
		}
	}
	if got := ui.LangForFile("CLAUDE.md"); got != "markdown" {
		t.Errorf("LangForFile = %q", got)
	}
}
