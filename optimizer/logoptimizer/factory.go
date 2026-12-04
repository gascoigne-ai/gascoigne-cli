package logoptimizer

import (
	"slices"

	"github.com/gascoigne-ai/gascoigne-cli/component"
)

const (
	typ    = "log"
	family = "log"
)

// NewFactory returns the factory that builds the "log" optimizer and puts it in the "log" family.
func NewFactory() component.Factory {
	return component.NewOptimizerFactory(typ, family,
		func() *Config {
			return &Config{Context: 2, DropDebug: true, MaxLines: 300,
				Passes: slices.Clone(defaultPasses), Bursts: false, Outliers: outliersRatio, Rarity: false, Miner: minerRegex, DrainDepth: 4, DrainSimilarity: 0.6, DrainMaxChildren: 100, DrainMaxVars: 2, DrainVariants: 3}
		},
		func(cfg *Config) component.Component { return &Optimizer{cfg: cfg} })
}
