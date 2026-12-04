package testoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "test"
	family = "test"
)

// NewFactory returns the factory that builds the "test" optimizer and puts it in the "test" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{CoverageBelow: 80} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
