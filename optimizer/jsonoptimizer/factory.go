package jsonoptimizer

import (
	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/jsonx"
)

const (
	typ    = "json"
	family = "data"
)

// NewFactory returns the factory that builds the "json" optimizer and puts it in the "data" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		jsonx.Default,
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
