package pkgoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "pkg"
	family = "pkg"
)

// NewFactory returns the factory that builds the "pkg" optimizer and puts it in the "pkg" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{TreeDepth: 5} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
