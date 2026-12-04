package denseoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "dense"
	family = "core"
)

// NewFactory returns the factory that builds the "dense" optimizer and puts it in the "core" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		defaults,
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
