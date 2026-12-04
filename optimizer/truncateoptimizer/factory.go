package truncateoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "truncate"
	family = "core"
)

// NewFactory returns the factory that builds the "truncate" optimizer and puts it in the "core" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		defaults,
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
