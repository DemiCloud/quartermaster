package lintctx

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		lim     Limits
		lines   int
		words   int
		bytes   int
		reasons []string
	}{
		{"within", "a b\nc\n", Limits{10, 100}, 2, 3, 6, nil},
		{"no trailing newline", "a b\nc", Limits{10, 100}, 2, 3, 5, nil},
		{"empty", "", Limits{10, 100}, 0, 0, 0, nil},
		{"over lines", "a\nb\nc\n", Limits{2, 0}, 3, 3, 6, []string{"lines 3 > 2"}},
		{"over bytes", "abcdef\n", Limits{0, 5}, 1, 1, 7, []string{"bytes 7 > 5"}},
		{"over both", "abcdef\nx\n", Limits{1, 5}, 2, 2, 9, []string{"lines 2 > 1", "bytes 9 > 5"}},
		{"limits off", strings.Repeat("x\n", 500), Limits{}, 500, 500, 1000, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := write(t, t.TempDir(), "f.md", tc.body)
			got, err := Check(p, tc.lim)
			if err != nil {
				t.Fatal(err)
			}
			if got.Lines != tc.lines || got.Words != tc.words || got.Bytes != tc.bytes {
				t.Errorf("got %d/%d/%d lines/words/bytes, want %d/%d/%d",
					got.Lines, got.Words, got.Bytes, tc.lines, tc.words, tc.bytes)
			}
			if !reflect.DeepEqual(got.Reasons, tc.reasons) {
				t.Errorf("reasons = %v, want %v", got.Reasons, tc.reasons)
			}
		})
	}
}

func TestCheckMissing(t *testing.T) {
	if _, err := Check(filepath.Join(t.TempDir(), "nope.md"), Limits{}); err == nil {
		t.Fatal("want error for missing file")
	}
}

func TestDups(t *testing.T) {
	dir := t.TempDir()
	shared := "- Never push unless the user asks."
	both := "- Conventional commits only, please."
	a := write(t, dir, "a.md", "# Git\n"+shared+"\n"+both+"\n```\n| - | - |\nshort\n"+shared+"\n")
	b := write(t, dir, "b.md", "# Git\n"+shared+"\n"+both+"\n```\nshort\n")
	c := write(t, dir, "c.md", "# Git\n"+shared+"\nunique line in file c only\n")
	paths := []string{a, b, c}

	got, err := Dups(paths, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []Dup{
		{shared, []string{a, b, c}},
		{both, []string{a, b}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("min 2: got %+v, want %+v", got, want)
	}

	got, err = Dups(paths, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Line != shared || len(got[0].Files) != 3 {
		t.Errorf("min 3: got %+v", got)
	}
}

func TestDupsSameFileCountsOnce(t *testing.T) {
	p := write(t, t.TempDir(), "a.md", "repeated line of sufficient length\nrepeated line of sufficient length\n")
	got, err := Dups([]string{p}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("got %+v, want none", got)
	}
}

func TestDupsMissingFile(t *testing.T) {
	if _, err := Dups([]string{filepath.Join(t.TempDir(), "nope.md")}, 2); err == nil {
		t.Fatal("want error for missing file")
	}
}
