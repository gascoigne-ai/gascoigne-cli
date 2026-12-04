package lsoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "ls"
	family = "fs"
)

// NewFactory returns the factory that builds the "ls" optimizer and puts it in the "fs" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{SizesUpTo: 60, Width: 120, MaxPerDir: 12} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
