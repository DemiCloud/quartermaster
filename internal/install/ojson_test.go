package install

import (
	"bytes"
	"testing"
)

func TestParseNodeRoundTrip(t *testing.T) {
	docs := []string{
		`{}`,
		`[]`,
		`{
  "a": 1,
  "b": [
    1,
    2
  ],
  "c": {
    "d": null
  }
}`,
		`{
  "name": "café",
  "esc": "\u00e9"
}`,
		`{
  "a": 1.0,
  "b": 1e3
}`,
		`{
  "s": "<a href=\"&\">"
}`,
		`{
  "a": true,
  "b": false,
  "c": null
}`,
		`{
  "o": {},
  "a": []
}`,
		`[
  {
    "x": [
      []
    ]
  },
  "ünïcode"
]`,
		`1.0`,
		`"plain"`,
		`true`,
	}
	for i, doc := range docs {
		n, err := ParseNode([]byte(doc))
		if err != nil {
			t.Fatalf("doc %d: ParseNode: %v", i, err)
		}
		got := n.Marshal()
		if !bytes.Equal(got, []byte(doc)) {
			t.Fatalf("doc %d: round trip mismatch\n got: %s\nwant: %s", i, got, doc)
		}
	}
}

func TestParseNodeTrailingWhitespace(t *testing.T) {
	n, err := ParseNode([]byte("{\"a\": 1}   \n\t"))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	if got := n.Marshal(); string(got) != "{\n  \"a\": 1\n}" {
		t.Fatalf("Marshal = %s", got)
	}
}

func TestSetExistingKeepsPosition(t *testing.T) {
	n, err := ParseNode([]byte(`{
  "a": 1,
  "b": 2,
  "c": 3
}`))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	n.Set("b", NewString("x"))
	want := `{
  "a": 1,
  "b": "x",
  "c": 3
}`
	if got := string(n.Marshal()); got != want {
		t.Fatalf("Marshal = %s, want %s", got, want)
	}
}

func TestSetAppendsNewKey(t *testing.T) {
	n, err := ParseNode([]byte(`{
  "a": 1
}`))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	n.Set("z", NewArray(NewString("y")))
	want := `{
  "a": 1,
  "z": [
    "y"
  ]
}`
	if got := string(n.Marshal()); got != want {
		t.Fatalf("Marshal = %s, want %s", got, want)
	}
}

func TestDelete(t *testing.T) {
	n, err := ParseNode([]byte(`{
  "a": 1,
  "b": 2,
  "c": 3
}`))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	n.Delete("b")
	if n.Get("b") != nil {
		t.Fatal("Get(b) after Delete = non-nil")
	}
	want := `{
  "a": 1,
  "c": 3
}`
	if got := string(n.Marshal()); got != want {
		t.Fatalf("Marshal = %s, want %s", got, want)
	}
	// Deleting an absent key is a no-op.
	n.Delete("nope")
	if got := string(n.Marshal()); got != want {
		t.Fatalf("Marshal after no-op Delete = %s, want %s", got, want)
	}
}

func TestGet(t *testing.T) {
	n, err := ParseNode([]byte(`{
  "a": {
    "b": 1
  }
}`))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	if n.Get("missing") != nil {
		t.Fatal("Get(missing) = non-nil")
	}
	inner := n.Get("a")
	if inner == nil || inner.Kind != Object {
		t.Fatal("Get(a) = nil or not Object")
	}
	if v := inner.Get("b"); v == nil || v.Raw != "1" {
		t.Fatalf("Get(b) = %+v", v)
	}
	// Get on a non-object returns nil.
	if inner.Get("b").Get("c") != nil {
		t.Fatal("Get on scalar = non-nil")
	}
}

func TestCloneIndependence(t *testing.T) {
	n, err := ParseNode([]byte(`{
  "a": [
    1,
    2
  ],
  "b": "x"
}`))
	if err != nil {
		t.Fatalf("ParseNode: %v", err)
	}
	c := n.Clone()
	c.Set("a", NewArray())
	c.Set("b", NewString("y"))
	c.Set("new", NewObject())
	c.Delete("b")
	if got := string(n.Marshal()); got != `{
  "a": [
    1,
    2
  ],
  "b": "x"
}` {
		t.Fatalf("original changed after clone mutation:\n%s", got)
	}
	if got := string(c.Marshal()); got != `{
  "a": [],
  "new": {}
}` {
		t.Fatalf("clone = %s", got)
	}
}

func TestNewStringNoHTMLEscaping(t *testing.T) {
	if got := NewString(`<a href="&">`).Raw; got != `"<a href=\"&\">"` {
		t.Fatalf("NewString Raw = %s", got)
	}
}

func TestParseNodeInvalid(t *testing.T) {
	bads := []string{
		``,
		`   `,
		`{"a": 1`,
		`[1, 2`,
		`{"a": }`,
		`{} {}`,
		`{"a": 1} "b"`,
		`nul`,
		`{"a": 1,}`,
	}
	for _, s := range bads {
		if _, err := ParseNode([]byte(s)); err == nil {
			t.Errorf("ParseNode(%q) = nil error, want error", s)
		}
	}
}
