package k8soptimizer

import "github.com/gascoigne-ai/gascoigne-cli/component"

const (
	typ    = "k8s"
	family = "k8s"
)

// NewFactory returns the factory that builds the "k8s" optimizer and puts it in the "k8s" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{MaxItems: 15, MaxRows: 30, MaxCell: 60, NotesLines: 8}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
