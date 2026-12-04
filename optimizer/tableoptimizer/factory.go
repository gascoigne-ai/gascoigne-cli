package tableoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "table"
	family = "table"
)

// NewFactory returns the factory that builds the "table" optimizer and puts it in the "table" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{MaxRows: 30, MaxCell: 60} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
