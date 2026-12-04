package grepoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "grep"
	family = "search"
)

// NewFactory returns the factory that builds the "grep" optimizer and puts it in the "search" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{MaxPerFile: 20, MaxFiles: 100, MaxLineLen: 160} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
