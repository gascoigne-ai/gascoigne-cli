package cloudoptimizer

import (
	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/jsonx"
)

const (
	typ    = "cloud"
	family = "cloud"
)

// NewFactory returns the factory that builds the "cloud" optimizer and puts it in the "cloud" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{JSON: *jsonx.Default(), MaxRows: 30, MaxCell: 60, MaxObjects: 30}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
