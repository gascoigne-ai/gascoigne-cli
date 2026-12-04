// Package payload is the data model flowing through pipelines.
package payload

import (
	"maps"
	"slices"
	"strings"

	"github.com/gascoigne-ai/gascoigne-cli/tokens"
)

// Kind says where the text of a block came from, so routes and optimizers can tell
// command output from tool results, chat messages and JSON documents.
type Kind string

// The block kinds.
const (
	CmdOutput  Kind = "cmd_output"
	ToolResult Kind = "tool_result"
	Message    Kind = "message"
	JSON       Kind = "json"
)

// Well-known attribute keys.
const (
	AttrFile      = "file"
	AttrCmd       = "cmd"
	AttrTool      = "tool"
	AttrURL       = "url"
	AttrQuery     = "query"       // what the agent looks for; guides lossy selection
	AttrSession   = "session"     // agent session, for per-session stats
	AttrAgent     = "agent"       // agent name, for per-agent stats
	AttrModel     = "model"       // LLM model, for per-model stats
	AttrSkip      = "skip_reason" // why nothing was optimized, with facts: set by bypassing filters or no-op optimizers
	AttrRaw       = "raw"
	AttrRawID     = "raw_id"
	AttrRoute     = "route"
	AttrRawTokens = "raw_tokens"
	AttrOutTokens = "out_tokens"
	AttrExit      = "exit"   // exit code of the command that produced the text, when known
	AttrRunMS     = "run_ms" // how long that command ran, in milliseconds
	AttrCwd       = "cwd"    // directory it ran in
)

// Block is one piece of text with its kind and, once detected, its content type.
type Block struct {
	Kind Kind   `json:"kind"`
	Text string `json:"text"`
	// Type is the detected content type (see package detect); empty until detected.
	Type string `json:"type,omitempty"`
}

// Payload is the unit every pipeline stage works on: text blocks plus string
// attributes that describe where they came from (see the Attr keys).
type Payload struct {
	Blocks []Block           `json:"blocks"`
	Attrs  map[string]string `json:"attrs,omitempty"`
}

// New returns a payload with one block of the given kind and text, and empty attrs.
func New(kind Kind, text string) *Payload {
	return &Payload{Blocks: []Block{{Kind: kind, Text: text}}, Attrs: map[string]string{}}
}

// Clone copies the blocks and attrs, so a stage can change the copy and leave the
// original intact.
func (p *Payload) Clone() *Payload {
	return &Payload{Blocks: slices.Clone(p.Blocks), Attrs: maps.Clone(p.Attrs)}
}

// Kind is the kind of the first block; empty payloads have no kind.
func (p *Payload) Kind() Kind {
	if len(p.Blocks) == 0 {
		return ""
	}
	return p.Blocks[0].Kind
}

// Text joins the text of all blocks with newlines.
func (p *Payload) Text() string {
	texts := make([]string, len(p.Blocks))
	for i, b := range p.Blocks {
		texts[i] = b.Text
	}
	return strings.Join(texts, "\n")
}

// Tokens estimates the token count of all blocks together.
func (p *Payload) Tokens() int {
	n := 0
	for _, b := range p.Blocks {
		n += tokens.Estimate(b.Text)
	}
	return n
}

// SameContent reports whether blocks are identical; attrs are ignored.
func (p *Payload) SameContent(other *Payload) bool {
	return slices.Equal(p.Blocks, other.Blocks)
}

// Set stores an attr, creating the attrs map when the payload has none.
func (p *Payload) Set(key, value string) {
	if p.Attrs == nil {
		p.Attrs = map[string]string{}
	}
	p.Attrs[key] = value
}

// Rewrite replaces the text of every block whose Type is one of types with
// fn's result. Optimizers use it to touch only content they understand.
func (p *Payload) Rewrite(fn func(block Block) (string, error), types ...string) error {
	for i, b := range p.Blocks {
		if !slices.Contains(types, b.Type) {
			continue
		}
		text, err := fn(b)
		if err != nil {
			return err
		}
		p.Blocks[i].Text = text
	}
	return nil
}

// Family is the family part of a type: "test" for "test/jest".
func Family(typ string) string {
	family, _, _ := strings.Cut(typ, "/")
	return family
}

// RewriteFamily is Rewrite for every block whose type belongs to family: the
// part before the "/" of "family/dialect". fn returns b.Text to leave a block
// as it is. Optimizers that handle a family and pick the dialect themselves use it.
func (p *Payload) RewriteFamily(fn func(block Block) (string, error), family string) error {
	for i, b := range p.Blocks {
		if Family(b.Type) != family {
			continue
		}
		text, err := fn(b)
		if err != nil {
			return err
		}
		p.Blocks[i].Text = text
	}
	return nil
}

// Key identifies the source of a payload across runs, so the ledger can
// remember which sources optimize badly. Empty means untrackable.
func (p *Payload) Key() string {
	if f := p.Attrs[AttrFile]; f != "" {
		return "file:" + f
	}
	if u := p.Attrs[AttrURL]; u != "" {
		return "url:" + u
	}
	if c := strings.Join(strings.Fields(p.Attrs[AttrCmd]), " "); c != "" {
		return "cmd:" + c
	}
	if t := p.Attrs[AttrTool]; t != "" {
		return "tool:" + t
	}
	return ""
}
