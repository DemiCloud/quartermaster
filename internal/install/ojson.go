// Package install provides helpers for installing and managing settings.
package install

import (
	"fmt"
	"strings"
)

// Kind is the type of a JSON node.
type Kind int

const (
	// Scalar is a JSON scalar: string, number, true, false or null.
	Scalar Kind = iota
	// Object is a JSON object.
	Object
	// Array is a JSON array.
	Array
)

// Node is an order- and byte-preserving JSON value.
type Node struct {
	Kind  Kind
	Raw   string // Scalar only: exact source text (string with quotes/escapes, number, true/false/null)
	Keys  []string
	Vals  map[string]*Node
	Items []*Node
}

// Marshal renders the node with 2-space indentation, matching
// Python's json.dumps(obj, indent=2, ensure_ascii=False) when scalars
// are raw. No trailing newline, no HTML escaping.
func (n *Node) Marshal() []byte {
	var sb strings.Builder
	n.marshalTo(&sb, 0)
	return []byte(sb.String())
}

func (n *Node) marshalTo(sb *strings.Builder, indent int) {
	switch n.Kind {
	case Scalar:
		sb.WriteString(n.Raw)
	case Object:
		if len(n.Keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteString("{\n")
		for i, k := range n.Keys {
			sb.WriteString(strings.Repeat("  ", indent+1))
			sb.WriteString(jsonString(k))
			sb.WriteString(": ")
			n.Vals[k].marshalTo(sb, indent+1)
			if i < len(n.Keys)-1 {
				sb.WriteString(",")
			}
			sb.WriteString("\n")
		}
		sb.WriteString(strings.Repeat("  ", indent))
		sb.WriteString("}")
	case Array:
		if len(n.Items) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteString("[\n")
		for i, it := range n.Items {
			sb.WriteString(strings.Repeat("  ", indent+1))
			it.marshalTo(sb, indent+1)
			if i < len(n.Items)-1 {
				sb.WriteString(",")
			}
			sb.WriteString("\n")
		}
		sb.WriteString(strings.Repeat("  ", indent))
		sb.WriteString("]")
	}
}

// jsonString quotes a string the way Python json.dumps does with
// ensure_ascii=False: only required escapes, no HTML escaping.
func jsonString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		default:
			if r < 0x20 {
				sb.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// Get returns the value for key, or nil if n is not an Object or the key
// is absent.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != Object {
		return nil
	}
	return n.Vals[key]
}

// Set assigns v to key. An existing key keeps its position; a new key is
// appended.
func (n *Node) Set(key string, v *Node) {
	if n == nil || n.Kind != Object {
		return
	}
	if _, ok := n.Vals[key]; !ok {
		n.Keys = append(n.Keys, key)
	}
	n.Vals[key] = v
}

// Delete removes key from the object.
func (n *Node) Delete(key string) {
	if n == nil || n.Kind != Object {
		return
	}
	if _, ok := n.Vals[key]; !ok {
		return
	}
	delete(n.Vals, key)
	for i, k := range n.Keys {
		if k == key {
			n.Keys = append(n.Keys[:i], n.Keys[i+1:]...)
			break
		}
	}
}

// NewString returns a scalar node whose Raw is s quoted as a JSON string
// without HTML escaping.
func NewString(s string) *Node {
	return &Node{Kind: Scalar, Raw: jsonString(s)}
}

// NewObject returns an empty object node.
func NewObject() *Node {
	return &Node{Kind: Object, Vals: make(map[string]*Node)}
}

// NewArray returns an array node containing items.
func NewArray(items ...*Node) *Node {
	return &Node{Kind: Array, Items: items}
}

// Clone returns a deep copy of n.
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	c := &Node{Kind: n.Kind, Raw: n.Raw}
	switch n.Kind {
	case Object:
		c.Keys = append([]string(nil), n.Keys...)
		c.Vals = make(map[string]*Node, len(n.Vals))
		for k, v := range n.Vals {
			c.Vals[k] = v.Clone()
		}
	case Array:
		c.Items = make([]*Node, len(n.Items))
		for i, it := range n.Items {
			c.Items[i] = it.Clone()
		}
	}
	return c
}
