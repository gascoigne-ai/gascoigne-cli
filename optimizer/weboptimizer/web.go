// Package weboptimizer is the web family engine: web pages become markdown,
// and HTTP responses, accessibility snapshots and web search results are
// compacted. The dialect table picks the rules by the detected block type.
package weboptimizer

import (
	"context"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/htmlx"
	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/sample"
	"github.com/gascoigne-ai/gascoigne-cli/internal/detect"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

// Optimizer is the web family engine.
type Optimizer struct {
	component.Nop
	cfg *Config
}

// dialect is how one detected type is rewritten.
type dialect struct {
	run func(engine *Optimizer, text string, query []string) (string, error)
	// then is the type the block has afterwards; "" keeps it.
	then string
}

var dialects = map[string]dialect{
	// the doc engine takes the markdown from here
	detect.HTML:   {run: (*Optimizer).markdown, then: detect.Markdown},
	detect.HTTP:   {run: (*Optimizer).response},
	detect.ARIA:   {run: (*Optimizer).snapshot},
	detect.SEARCH: {run: (*Optimizer).results},
}

// Optimize rewrites each block of a web type; other blocks stay as they are.
func (o *Optimizer) Optimize(_ context.Context, data *payload.Payload) error {
	query := sample.Terms(data.Attrs[payload.AttrQuery])
	for i, block := range data.Blocks {
		rules, ok := dialects[block.Type]
		if !ok {
			continue
		}
		text, err := rules.run(o, block.Text, query)
		if err != nil {
			return err
		}
		data.Blocks[i].Text = text
		if rules.then != "" {
			data.Blocks[i].Type = rules.then
		}
	}
	return nil
}

func (o *Optimizer) markdown(text string, _ []string) (string, error) {
	return htmlx.Markdown(text, o.cfg.HTML.Links)
}

func (o *Optimizer) response(text string, query []string) (string, error) {
	return (&httpDialect{cfg: &o.cfg.HTTP}).shrink(text, query), nil
}

func (o *Optimizer) snapshot(text string, query []string) (string, error) {
	return (&ariaDialect{cfg: &o.cfg.ARIA}).shrink(text, query), nil
}

func (o *Optimizer) results(text string, query []string) (string, error) {
	return (&searchDialect{cfg: &o.cfg.Search}).shrink(text, query), nil
}
