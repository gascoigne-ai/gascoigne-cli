package dataoptimizer

import (
	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/jsonx"
)

const (
	typ    = "data"
	family = "data"
)

// NewFactory returns the factory that builds the "data" optimizer and puts it in the "data" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{JSON: *jsonx.Default(), MaxRows: 30, MaxCell: 60, MaxItems: 20, MaxOutputLines: 30}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
