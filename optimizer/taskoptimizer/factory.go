package taskoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "task"
	family = "task"
)

// NewFactory returns the factory that builds the "task" optimizer and puts it in the "task" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{} },
		func(*Config) component.Component { return Optimizer{} })
}
