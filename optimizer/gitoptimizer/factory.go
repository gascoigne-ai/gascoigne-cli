package gitoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "git"
	family = "vcs"
)

// NewFactory returns the factory that builds the "git" optimizer and puts it in the "vcs" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config { return &Config{ContextLines: 1, MaxFileLines: 200, MinMoveLines: 4} },
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
