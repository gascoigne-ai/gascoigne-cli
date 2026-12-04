package docoptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "doc"
	family = "doc"
)

// NewFactory returns the factory that builds the "doc" optimizer and puts it in the "doc" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{MaxCodeLines: 40, ManDrop: []string{"SEE ALSO", "AUTHOR", "AUTHORS", "REPORTING BUGS", "COPYRIGHT", "HISTORY", "COLOPHON"}}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
