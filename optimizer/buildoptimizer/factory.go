package buildoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "build"
	family = "build"
)

// NewFactory returns the factory that builds the "build" optimizer and puts it in the "build" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{MaxFrame: 4} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
