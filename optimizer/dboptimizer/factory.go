package dboptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "db"
	family = "db"
)

// NewFactory returns the factory that builds the "db" optimizer and puts it in the "db" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{MaxRows: 30, MaxCell: 80, PlanMinShare: 0.02} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
