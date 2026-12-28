package policy

import (
	"bytes"
	"errors"

	toml "github.com/pelletier/go-toml/v2"
)

// Marshal renders p as ladder.toml text that Parse reads back unchanged.
// Comments in an earlier file are not part of a Policy and are not written.
// A policy with no tiers or no backends is refused: the file format reads an
// absent list as "keep the defaults".
func Marshal(p Policy) ([]byte, error) {
	if len(p.Tiers) == 0 || len(p.Backends) == 0 {
		return nil, errors.New("policy: at least one tier and one endpoint are required")
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if p.Ladder.ExemptAgents == nil {
		p.Ladder.ExemptAgents = []string{}
	}
	b, err := toml.Marshal(p)
	if err != nil {
		return nil, err
	}
	if _, err := Parse(bytes.NewReader(b)); err != nil {
		return nil, err
	}
	return b, nil
}
