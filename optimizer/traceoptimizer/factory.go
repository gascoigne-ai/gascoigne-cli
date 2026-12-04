package traceoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "trace"
	family = "core"
)

// NewFactory returns the factory that builds the "trace" optimizer and puts it in the "core" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{Families: []string{"test", "build", "task", "log", "doc"}, MaxPeriod: 12, MinRepeats: 3, MinGoroutines: 3, MinFrames: 3}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
