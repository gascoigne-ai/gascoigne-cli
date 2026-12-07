// Package service builds components from config, wires pipelines and runs them.
package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

// Options are the settings New takes besides the config.
type Options struct {
	Logger *slog.Logger
	// Attrs are added to every payload unless already set (e.g. CLI -attr flags).
	Attrs map[string]string
	// Remote, when set, optimizes every payload in place of this service:
	// only receivers and exporters are built, so a short CLI run can hand its
	// payload to a long-lived process that keeps the rest warm.
	Remote Remote
	// KeepExtensions builds the extensions of a Remote service too, for
	// receivers that read the ledger themselves.
	KeepExtensions bool
}

// Remote runs a pipeline's filters, router, optimizers and ledger
// bookkeeping (Pipeline.Optimize) somewhere else.
type Remote func(ctx context.Context, pipeline string, data *payload.Payload) (*payload.Payload, error)

// Service owns the components built from a config and runs their pipelines.
type Service struct {
	log        *slog.Logger
	attrs      map[string]string
	remote     Remote
	keep       bool // extensions are built although remote is set
	factories  map[component.Kind]map[string]component.Factory
	extensions map[component.ID]component.Component
	filters    map[string]component.Filter
	optimizers map[string]component.Optimizer
	families   map[string]string // optimizer id → family
	exporters  map[string]component.Exporter
	receivers  map[string][]component.Receiver // by pipeline
	pipelines  map[string]*Pipeline
	ledger     component.Ledger
	started    []component.Component
}

// New builds every component the config names, using the given factories. It does
// not start them; see Start.
func New(ctx context.Context, cfg *config.Config, factories []component.Factory, opts Options) (*Service, error) {
	s := &Service{
		log:        opts.Logger,
		attrs:      opts.Attrs,
		remote:     opts.Remote,
		keep:       opts.KeepExtensions,
		factories:  map[component.Kind]map[string]component.Factory{},
		extensions: map[component.ID]component.Component{},
		filters:    map[string]component.Filter{},
		optimizers: map[string]component.Optimizer{},
		families:   map[string]string{},
		exporters:  map[string]component.Exporter{},
		pipelines:  map[string]*Pipeline{},
		receivers:  map[string][]component.Receiver{},
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	for _, f := range factories {
		if s.factories[f.Kind()] == nil {
			s.factories[f.Kind()] = map[string]component.Factory{}
		}
		s.factories[f.Kind()][f.Type()] = f
	}
	if err := s.build(ctx, cfg); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) build(ctx context.Context, cfg *config.Config) error {
	if s.remote == nil || s.keep {
		if err := s.buildExtensions(ctx, cfg); err != nil {
			return err
		}
	}
	if s.remote == nil {
		if err := s.buildStages(ctx, cfg); err != nil {
			return err
		}
	}
	if err := buildAll(ctx, s, component.KindExporter, cfg.Exporters, s.exporters); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Pipelines)) {
		pc := cfg.Pipelines[name]
		pl := &Pipeline{name: name, svc: s, router: cfg.RouterFor(pc)}
		if len(pl.router.Optimizers()) > 0 && s.ledger == nil && s.remote == nil {
			return fmt.Errorf("pipeline %s: optimizers need a ledger extension to keep originals retrievable", name)
		}
		for _, id := range pc.Filters {
			pl.filters = append(pl.filters, named[component.Filter]{id, s.filters[id]})
		}
		for _, id := range pc.Exporters {
			pl.exporters = append(pl.exporters, named[component.Exporter]{id, s.exporters[id]})
		}
		for _, id := range pc.Receivers {
			c, err := s.create(ctx, component.KindReceiver, id, cfg.Receivers[id], pl)
			if err != nil {
				return err
			}
			r, ok := c.(component.Receiver)
			if !ok {
				return fmt.Errorf("receiver %s: does not implement Receiver", id)
			}
			s.receivers[name] = append(s.receivers[name], r)
		}
		s.pipelines[name] = pl
	}
	return nil
}

// buildExtensions builds the extensions; the first ledger among them serves the pipelines.
func (s *Service) buildExtensions(ctx context.Context, cfg *config.Config) error {
	for _, id := range slices.Sorted(maps.Keys(cfg.Extensions)) {
		c, err := s.create(ctx, component.KindExtension, id, cfg.Extensions[id], nil)
		if err != nil {
			return err
		}
		pid, err := component.ParseID(id)
		if err != nil {
			return err
		}
		s.extensions[pid] = c
		if l, ok := c.(component.Ledger); ok && s.ledger == nil {
			s.ledger = l
		}
	}
	return nil
}

// buildStages builds what Pipeline.Optimize runs.
func (s *Service) buildStages(ctx context.Context, cfg *config.Config) error {
	if err := buildAll(ctx, s, component.KindFilter, cfg.Filters, s.filters); err != nil {
		return err
	}
	return buildAll(ctx, s, component.KindOptimizer, cfg.Optimizers, s.optimizers)
}

func buildAll[T any](ctx context.Context, svc *Service, kind component.Kind, comps config.Components, into map[string]T) error {
	for _, id := range slices.Sorted(maps.Keys(comps)) {
		c, err := svc.create(ctx, kind, id, comps[id], nil)
		if err != nil {
			return err
		}
		t, ok := c.(T)
		if !ok {
			return fmt.Errorf("%s %s: does not implement %s", kind, id, kind)
		}
		into[id] = t
	}
	return nil
}

func (s *Service) create(ctx context.Context, kind component.Kind, rawID string, node config.Node, pl *Pipeline) (component.Component, error) {
	id, err := component.ParseID(rawID)
	if err != nil {
		return nil, err
	}
	f, ok := s.factories[kind][id.Type]
	if !ok {
		return nil, fmt.Errorf("%s %s: unknown type %q", kind, id, id.Type)
	}
	cfg := f.DefaultConfig()
	if err := config.DecodeNode(node, cfg); err != nil {
		return nil, fmt.Errorf("%s %s: %w", kind, id, err)
	}
	if v, ok := cfg.(component.Validator); ok {
		if err := v.Validate(); err != nil {
			return nil, fmt.Errorf("%s %s: %w", kind, id, err)
		}
	}
	if kind == component.KindOptimizer {
		s.families[rawID] = f.Family()
	}
	set := component.Settings{ID: id, Logger: s.log.With(string(kind), id.String())}
	if pl != nil {
		set.Pipeline = pl
	}
	return f.Create(ctx, set, cfg)
}

// Start starts components dependencies-first: extensions, exporters,
// optimizers, filters, receivers. On failure, already started ones are shut down.
func (s *Service) Start(ctx context.Context) error {
	var order []component.Component
	for _, id := range slices.SortedFunc(maps.Keys(s.extensions), func(left, right component.ID) int {
		return cmp.Compare(left.String(), right.String())
	}) {
		order = append(order, s.extensions[id])
	}
	order = appendSorted(order, s.exporters)
	order = appendSorted(order, s.optimizers)
	order = appendSorted(order, s.filters)
	for _, name := range s.pipelineNames() {
		for _, r := range s.receivers[name] {
			order = append(order, r)
		}
	}
	for _, c := range order {
		if err := c.Start(ctx, s); err != nil {
			return errors.Join(err, s.Shutdown(ctx))
		}
		s.started = append(s.started, c)
	}
	return nil
}

func appendSorted[T component.Component](order []component.Component, items map[string]T) []component.Component {
	for _, id := range slices.Sorted(maps.Keys(items)) {
		order = append(order, items[id])
	}
	return order
}

// Run runs the receivers of the named pipelines (all when none are named)
// until they finish or ctx is done.
func (s *Service) Run(ctx context.Context, pipelines ...string) error {
	if len(pipelines) == 0 {
		pipelines = s.pipelineNames()
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, name := range pipelines {
		if _, ok := s.pipelines[name]; !ok {
			return fmt.Errorf("no pipeline %q", name)
		}
		for _, r := range s.receivers[name] {
			wg.Go(func() {
				if err := r.Run(ctx); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Shutdown stops started components in reverse order.
func (s *Service) Shutdown(ctx context.Context) error {
	var errs []error
	for _, c := range slices.Backward(s.started) {
		errs = append(errs, c.Shutdown(ctx))
	}
	s.started = nil
	return errors.Join(errs...)
}

// Extension returns the configured extension with the given ID. It makes Service a
// component.Host.
func (s *Service) Extension(id component.ID) (component.Component, bool) {
	c, ok := s.extensions[id]
	return c, ok
}

// Ledger returns the ledger extension, or nil when none is configured.
func (s *Service) Ledger() component.Ledger { return s.ledger }

// Pipeline returns the pipeline with the given name.
func (s *Service) Pipeline(name string) (*Pipeline, bool) {
	pl, ok := s.pipelines[name]
	return pl, ok
}

// pipelineNames returns the names of all pipelines, sorted.
func (s *Service) pipelineNames() []string {
	return slices.Sorted(maps.Keys(s.pipelines))
}

type named[T any] struct {
	id string
	c  T
}
