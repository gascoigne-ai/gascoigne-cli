package catoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "cat"
	family = "fs"
)

// NewFactory returns the factory that builds the "cat" optimizer and puts it in the "fs" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{Mode: Auto, CleanMinTokens: 800, OutlineMinTokens: 4000, MinBody: 4} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
