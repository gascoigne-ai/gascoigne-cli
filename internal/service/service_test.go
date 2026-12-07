package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/extension/ledger"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/internal/registry"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

type empty struct{}

// words is text the upper fake shrinks by more than the pipeline's minimum
// saving (it drops the spaces).
var words = strings.Repeat("alpha beta ", 30)

type upper struct{ component.Nop }

func (upper) Optimize(_ context.Context, data *payload.Payload) error {
	for i := range data.Blocks {
		data.Blocks[i].Text = strings.ToUpper(strings.ReplaceAll(data.Blocks[i].Text, " ", ""))
	}
	return nil
}

type noop struct{ component.Nop }

func (noop) Optimize(context.Context, *payload.Payload) error { return nil }

type boom struct{ component.Nop }

func (boom) Optimize(_ context.Context, data *payload.Payload) error {
	data.Blocks[0].Text = "partial"
	return errors.New("boom")
}

type grow struct{ component.Nop }

func (grow) Optimize(_ context.Context, data *payload.Payload) error {
	data.Blocks[0].Text = strings.ReplaceAll(data.Blocks[0].Text, " ", " | ")
	return nil
}

type capture struct {
	component.Nop
	got []*payload.Payload
}

func (c *capture) Export(_ context.Context, data *payload.Payload) error {
	c.got = append(c.got, data)
	return nil
}

func factory[C component.Component](kind component.Kind, typ string, instance C) component.Factory {
	return component.NewFactory(kind, typ, func() *empty { return &empty{} },
		func(context.Context, component.Settings, *empty) (component.Component, error) { return instance, nil },
		component.WithFamily("test"))
}

const cfgYAML = `
extensions: { ledger: {} }
receivers: { stdin: {} }
filters: { bypass: {}, history: { max_failures: 1 } }
optimizers: { upper: {}, boom: {}, passthrough: {} }
exporters: { capture: {} }
router:
  routes:
    - { name: up, match: { attrs: { cmd: "up *" } }, optimizers: [upper] }
    - { name: fail, match: { attrs: { cmd: "boom*" } }, optimizers: [boom] }
  default: [passthrough]
pipelines:
  cli: { receivers: [stdin], filters: [bypass, history], exporters: [capture] }
`

func newService(t *testing.T, yaml string) (*Service, *capture) {
	t.Helper()
	t.Setenv(ledger.EnvPath, filepath.Join(t.TempDir(), "l.db"))
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	exp := &capture{}
	factories := append(registry.Factories(),
		factory(component.KindOptimizer, "passthrough", noop{}),
		factory(component.KindOptimizer, "upper", upper{}),
		factory(component.KindOptimizer, "boom", boom{}),
		factory(component.KindOptimizer, "grow", grow{}),
		factory(component.KindExporter, "capture", exp),
	)
	s, err := New(t.Context(), cfg, factories, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Shutdown(context.Background()) })
	return s, exp
}

func process(t *testing.T, svc *Service, cmd, text string, attrs ...string) *payload.Payload {
	t.Helper()
	p := payload.New(payload.CmdOutput, text)
	p.Set(payload.AttrCmd, cmd)
	for i := 0; i < len(attrs); i += 2 {
		p.Set(attrs[i], attrs[i+1])
	}
	pl, _ := svc.Pipeline("cli")
	out, err := pl.Process(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOptimizedIsReversible(t *testing.T) {
	s, exp := newService(t, cfgYAML)
	out := process(t, s, "up x", words+"\n")
	if out.Text() != strings.ToUpper(strings.ReplaceAll(words, " ", ""))+"\n" || len(exp.got) != 1 {
		t.Fatalf("out = %q, exported %d", out.Text(), len(exp.got))
	}
	id := out.Attrs[payload.AttrRawID]
	key, raw, err := s.Ledger().GetRaw(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if key != "cmd:up x" || raw.Text() != words+"\n" {
		t.Fatalf("raw = %q %q", key, raw.Text())
	}
}

func TestUnchangedHasNoRawID(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	if out := process(t, s, "ls", "a"); out.Attrs[payload.AttrRawID] != "" {
		t.Fatalf("raw_id set for unchanged payload: %v", out.Attrs)
	}
}

func TestBypassIsVerbatim(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	out := process(t, s, "up x", "hello", payload.AttrRaw, "true")
	if out.Text() != "hello" || out.Attrs[payload.AttrRawID] != "" {
		t.Fatalf("out = %+v", out)
	}
}

func TestOptimizerErrorFallsBackAndIsLearned(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	if out := process(t, s, "boom", "orig"); out.Text() != "orig" {
		t.Fatalf("out = %q, want original", out.Text())
	}
	if f, _ := s.Ledger().Failures(t.Context(), "cmd:boom"); f.Count != 1 {
		t.Fatalf("failures = %+v, want 1", f)
	}
	// Second run is bypassed by history before reaching the optimizer.
	if err := s.Ledger().MarkFailure(t.Context(), "cmd:up x", component.ReasonRawRequested); err != nil {
		t.Fatal(err)
	}
	if out := process(t, s, "up x", "hello"); out.Text() != "hello" {
		t.Fatalf("known-bad key optimized: %q", out.Text())
	}
}

func TestOptionsAttrsDoNotOverride(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	s.attrs = map[string]string{payload.AttrCmd: "up from-cli", "extra": "1"}
	out := process(t, s, "ls", "a")
	if out.Attrs[payload.AttrCmd] != "ls" || out.Attrs["extra"] != "1" {
		t.Fatalf("attrs = %v", out.Attrs)
	}
}

func TestOptimizersRequireLedger(t *testing.T) {
	yaml := strings.Replace(cfgYAML, "extensions: { ledger: {} }", "", 1)
	yaml = strings.Replace(yaml, "history: { max_failures: 1 }", "", 1)
	yaml = strings.Replace(yaml, "[bypass, history]", "[bypass]", 1)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	factories := append(registry.Factories(),
		factory(component.KindOptimizer, "passthrough", noop{}),
		factory(component.KindOptimizer, "upper", upper{}),
		factory(component.KindOptimizer, "boom", boom{}),
		factory(component.KindExporter, "capture", &capture{}))
	if _, err := New(t.Context(), cfg, factories, Options{}); err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Fatalf("err = %v, want ledger requirement", err)
	}
}

func TestUnknownTypeAndBadConfig(t *testing.T) {
	for _, tt := range []struct{ from, to, want string }{
		{"capture: {}", "nope: {}", `unknown type "nope"`},
		{"history: { max_failures: 1 }", "history: { max_failures: 0 }", "max_failures"},
		{"history: { max_failures: 1 }", "history: { bogus: 1 }", "field bogus"},
	} {
		yaml := strings.Replace(cfgYAML, tt.from, tt.to, 1)
		yaml = strings.Replace(yaml, "exporters: [capture]", "exporters: []", 1)
		cfg, err := config.Parse([]byte(yaml))
		if err != nil {
			t.Fatal(err)
		}
		factories := append(registry.Factories(),
			factory(component.KindOptimizer, "passthrough", noop{}),
			factory(component.KindOptimizer, "upper", upper{}),
			factory(component.KindOptimizer, "boom", boom{}))
		if _, err := New(t.Context(), cfg, factories, Options{}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.to, err, tt.want)
		}
	}
}

type recorder struct {
	name string
	log  *[]string
}

func (r recorder) Start(context.Context, component.Host) error {
	*r.log = append(*r.log, "start "+r.name)
	return nil
}
func (r recorder) Shutdown(context.Context) error {
	*r.log = append(*r.log, "stop "+r.name)
	return nil
}
func (recorder) Run(context.Context) error { return nil }
func (recorder) Filter(context.Context, *payload.Payload) (component.Decision, error) {
	return component.Continue, nil
}
func (recorder) Optimize(context.Context, *payload.Payload) error { return nil }
func (recorder) Export(context.Context, *payload.Payload) error   { return nil }

func TestLifecycleOrder(t *testing.T) {
	var log []string
	rec := func(kind component.Kind) component.Factory {
		return factory(kind, "r", recorder{string(kind), &log})
	}
	cfg, err := config.Parse([]byte(`
extensions: { r: {} }
receivers: { r: {} }
filters: { r: {} }
optimizers: { r: {} }
exporters: { r: {} }
pipelines: { p: { receivers: [r], filters: [r], exporters: [r] } }
`))
	if err != nil {
		t.Fatal(err)
	}
	factories := []component.Factory{
		rec(component.KindExtension), rec(component.KindReceiver), rec(component.KindFilter),
		rec(component.KindOptimizer), rec(component.KindExporter),
	}
	s, err := New(t.Context(), cfg, factories, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"start extension", "start exporter", "start optimizer", "start filter", "start receiver",
		"stop receiver", "stop filter", "stop optimizer", "stop exporter", "stop extension",
	}
	if !slices.Equal(log, want) {
		t.Fatalf("order = %v\nwant    %v", log, want)
	}
}

func TestStepsAndSessionRecorded(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	process(t, s, "up x", words, payload.AttrSession, "s1")
	process(t, s, "ls", "unchanged", payload.AttrSession, "s1")
	got, err := s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByOptimizer, Session: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Group != "upper" || got[0].Runs != 1 {
		t.Fatalf("by optimizer: %+v", got)
	}
	got, _ = s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByFamily})
	if len(got) != 1 || got[0].Group != "test" {
		t.Fatalf("by family: %+v", got)
	}
	got, _ = s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.BySession})
	if len(got) != 1 || got[0].Group != "s1" || got[0].Runs != 2 {
		t.Fatalf("by session: %+v", got)
	}
}

func TestCommandAndSkipFilterRecorded(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	process(t, s, "up -v x", words)
	process(t, s, "up x", "raw please", payload.AttrRaw, "true")
	got, err := s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByCommand})
	if err != nil || len(got) != 1 || got[0].Group != "up" || got[0].Runs != 2 {
		t.Fatalf("by command: %+v, %v", got, err)
	}
	got, _ = s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByReason})
	if len(got) != 1 || got[0].Group != "bypass" || got[0].Reason != "raw requested: attr raw=true (-raw, MCP raw)" {
		t.Fatalf("by reason: %+v", got)
	}
}

func TestReasonsRecorded(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	process(t, s, "boom", "orig")      // optimizer error
	process(t, s, "ls", "plain words") // unchanged
	process(t, s, "boom", "again")     // history bypass after the failure
	got, err := s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByReason})
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, st := range got {
		reasons[string(st.Outcome)+"/"+st.Group] = st.Reason
	}
	for key, want := range map[string]string{
		"error/boom":       "boom",
		"unchanged/-":      "no optimizer changed it · types: ",
		"bypassed/history": "cmd:boom failed 1× (max_failures 1), last: error at",
	} {
		if !strings.Contains(reasons[key], want) {
			t.Errorf("%s: reason %q, want containing %q (all: %v)", key, reasons[key], want, reasons)
		}
	}
}

func TestRemoteOptimizes(t *testing.T) {
	cfg, err := config.Parse([]byte(cfgYAML))
	if err != nil {
		t.Fatal(err)
	}
	exp := &capture{}
	var gotPipeline string
	var gotAttrs map[string]string
	remote := func(_ context.Context, pipeline string, data *payload.Payload) (*payload.Payload, error) {
		gotPipeline, gotAttrs = pipeline, data.Attrs
		data.Blocks[0].Text = "remote"
		return data, nil
	}
	// No upper/boom factories: a remote service builds no optimizers.
	s, err := New(t.Context(), cfg, append(registry.Factories(), factory(component.KindExporter, "capture", exp)), Options{Attrs: map[string]string{"session": "s1"}, Remote: remote})
	if err != nil {
		t.Fatal(err)
	}
	if s.Ledger() != nil {
		t.Fatal("remote service opened a ledger")
	}
	in := payload.New(payload.CmdOutput, "local")
	pl, _ := s.Pipeline("cli")
	out, err := pl.Process(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text() != "remote" || in.Text() != "local" || len(exp.got) != 1 {
		t.Fatalf("out %q, in %q, exported %d", out.Text(), in.Text(), len(exp.got))
	}
	if gotPipeline != "cli" || gotAttrs["session"] != "s1" {
		t.Fatalf("remote got pipeline %q attrs %v", gotPipeline, gotAttrs)
	}
}

func TestRemoteKeepsExtensions(t *testing.T) {
	cfg, err := config.Parse([]byte(cfgYAML))
	if err != nil {
		t.Fatal(err)
	}
	remote := func(_ context.Context, _ string, data *payload.Payload) (*payload.Payload, error) { return data, nil }
	// Still no upper/boom factories: filters and optimizers stay unbuilt.
	s, err := New(t.Context(), cfg, append(registry.Factories(), factory(component.KindExporter, "capture", &capture{})),
		Options{Remote: remote, KeepExtensions: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.Ledger() == nil {
		t.Fatal("no ledger for the receivers")
	}
}

func TestNotSmallerKeepsOriginal(t *testing.T) {
	s, _ := newService(t, strings.NewReplacer("default: [passthrough]", "default: [grow]", "passthrough: {} }", "passthrough: {}, grow: {} }").Replace(cfgYAML))
	out := process(t, s, "grow x", "a b c d\n")
	if out.Text() != "a b c d\n" || out.Attrs[payload.AttrRawID] != "" {
		t.Fatalf("out %q attrs %v", out.Text(), out.Attrs)
	}
}

// The event keeps the content type detected before optimizers ran, also when
// a filter bypassed the run, and several block types join sorted with "+".
func TestEventCarriesDetectedType(t *testing.T) {
	yaml := strings.Replace(strings.Replace(cfgYAML, "filters: { bypass", "filters: { detect: {}, bypass", 1),
		"filters: [bypass, history]", "filters: [detect, bypass, history]", 1)
	jsonText := `{"name": "alpha", "items": [1, 2, 3], "ok": true}`
	logText := strings.Repeat("2026-01-02T03:04:05Z INFO server started on port 8080\n", 3)
	for name, tt := range map[string]struct {
		cmd    string
		blocks []string
		attrs  []string
		want   string
	}{
		"optimized":  {cmd: "up x", blocks: []string{words}, want: "doc/text"},
		"bypassed":   {cmd: "up x", blocks: []string{jsonText}, attrs: []string{payload.AttrRaw, "true"}, want: "data/json"},
		"multiblock": {cmd: "up x", blocks: []string{logText, jsonText, logText}, want: "data/json+log/app"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newService(t, yaml)
			p := &payload.Payload{Attrs: map[string]string{payload.AttrCmd: tt.cmd}}
			for _, text := range tt.blocks {
				p.Blocks = append(p.Blocks, payload.Block{Text: text})
			}
			for i := 0; i < len(tt.attrs); i += 2 {
				p.Set(tt.attrs[i], tt.attrs[i+1])
			}
			pl, _ := s.Pipeline("cli")
			if _, err := pl.Process(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			got, err := s.Ledger().Stats(t.Context(), component.StatsQuery{By: component.ByType})
			if err != nil || len(got) != 1 || got[0].Group != tt.want {
				t.Fatalf("by type: %+v, %v; want one group %q", got, err, tt.want)
			}
		})
	}
}

func TestEventCarriesExitRuntimeAndCwd(t *testing.T) {
	s, _ := newService(t, cfgYAML)
	process(t, s, "up x", words, payload.AttrExit, "2", payload.AttrRunMS, "150", payload.AttrCwd, "work/repo")
	process(t, s, "up y", words, payload.AttrExit, "oops") // not a number: unknown, never a guess
	got, err := s.Ledger().(*ledger.Ledger).Recent(t.Context(), component.StatsQuery{}, 0, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("recent: %+v, %v", got, err)
	}
	bad, ok := got[0], got[1]
	if ok.ExitCode == nil || *ok.ExitCode != 2 || ok.Run == nil || *ok.Run != 150*time.Millisecond || ok.Cwd != "work/repo" {
		t.Fatalf("event %+v", ok)
	}
	if bad.ExitCode != nil || bad.Run != nil {
		t.Fatalf("a bad exit attr must read as unknown: %+v", bad)
	}
}
