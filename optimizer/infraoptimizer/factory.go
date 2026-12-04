package infraoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "infra"
	family = "infra"
)

// NewFactory returns the factory that builds the "infra" optimizer and puts it in the "infra" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{MaxPlanLines: 300, DiffContext: 3} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
