package install

import (
	"encoding/json"
	"errors"
)

// ParseNode parses b as a single JSON value. Surrounding whitespace is
// allowed; anything else after the value is an error. Scalar text is kept
// verbatim from the source (numbers like 1.0, escapes like \u00e9).
func ParseNode(b []byte) (*Node, error) {
	if !json.Valid(b) {
		return nil, errors.New("ojson: invalid JSON")
	}
	p := &parser{b: b}
	p.ws()
	n := p.value()
	p.ws()
	if p.i != len(b) {
		return nil, errors.New("ojson: trailing data after JSON value")
	}
	return n, nil
}

// parser walks input already vetted by json.Valid, so it only has to
// follow structure and slice out scalar text.
type parser struct {
	b []byte
	i int
}

func (p *parser) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() *Node {
	switch p.b[p.i] {
	case '{':
		p.i++
		n := &Node{Kind: Object, Vals: map[string]*Node{}}
		p.ws()
		if p.b[p.i] == '}' {
			p.i++
			return n
		}
		for {
			p.ws()
			var key string
			_ = json.Unmarshal([]byte(p.scalar()), &key) // valid by json.Valid
			p.ws()
			p.i++ // ':'
			p.ws()
			v := p.value()
			if _, dup := n.Vals[key]; !dup {
				n.Keys = append(n.Keys, key)
			}
			n.Vals[key] = v
			p.ws()
			c := p.b[p.i]
			p.i++
			if c == '}' {
				return n
			}
		}
	case '[':
		p.i++
		n := &Node{Kind: Array}
		p.ws()
		if p.b[p.i] == ']' {
			p.i++
			return n
		}
		for {
			p.ws()
			n.Items = append(n.Items, p.value())
			p.ws()
			c := p.b[p.i]
			p.i++
			if c == ']' {
				return n
			}
		}
	}
	return &Node{Kind: Scalar, Raw: p.scalar()}
}

// scalar slices out one string, number or literal.
func (p *parser) scalar() string {
	start := p.i
	if p.b[p.i] == '"' {
		p.i++
		for p.b[p.i] != '"' {
			if p.b[p.i] == '\\' {
				p.i++
			}
			p.i++
		}
		p.i++
		return string(p.b[start:p.i])
	}
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ',', ']', '}', ' ', '\t', '\n', '\r':
			return string(p.b[start:p.i])
		}
		p.i++
	}
	return string(p.b[start:p.i])
}
