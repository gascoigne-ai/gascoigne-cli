package weboptimizer

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/internal/detect"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

func TestDialectTable(t *testing.T) {
	want := []string{detect.ARIA, detect.HTML, detect.HTTP, detect.SEARCH}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(dialects)); !slices.Equal(got, want) {
		t.Fatalf("dialects %v, want %v", got, want)
	}
	for kind, rules := range dialects {
		then := ""
		if kind == detect.HTML {
			then = detect.Markdown // the doc engine takes it from here
		}
		if rules.then != then || rules.run == nil {
			t.Errorf("%s: then %q, want %q", kind, rules.then, then)
		}
	}
}

func TestOptimizeDispatchesByBlockType(t *testing.T) {
	factory := NewFactory()
	built, err := factory.Create(t.Context(), component.Settings{}, factory.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	const foreign = "- generic [ref=e1]:  \r\nLinks: [{\"title\":\"a\",\"url\":\"https://a.test\"}]\n<html></html>\n"
	input := &payload.Payload{Blocks: []payload.Block{
		{Text: foreign, Type: "log/app"},
		{Text: "<html><body><main><h1>Doc</h1></main></body></html>", Type: detect.HTML},
		{Text: "Links: [{\"title\":\"a\",\"url\":\"https://a.test\"}]\n", Type: detect.SEARCH},
		{Text: "- generic [ref=e1]:\n  - button \"Go\" [ref=e2]\n", Type: detect.ARIA},
		{Text: "HTTP/1.1 200 OK\nServer: x\n\nhi\n", Type: detect.HTTP},
	}}
	if err := built.(*Optimizer).Optimize(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	want := []payload.Block{
		{Text: foreign, Type: "log/app"},
		{Text: "# Doc\n", Type: detect.Markdown},
		{Text: "Links:\n- a: https://a.test\n", Type: detect.SEARCH},
		{Text: "- button \"Go\" [ref=e2]\n", Type: detect.ARIA},
		{Type: detect.HTTP},
	}
	for i, expected := range want {
		got := input.Blocks[i]
		if got.Type != expected.Type || expected.Text != "" && got.Text != expected.Text {
			t.Errorf("block %d = %q (%s), want %q (%s)", i, got.Text, got.Type, expected.Text, expected.Type)
		}
	}
	if got := input.Blocks[4].Text; strings.Contains(got, "Server") || !strings.Contains(got, "HTTP/1.1 200 OK") {
		t.Errorf("http block = %q", got)
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name  string
		spoil func(cfg *Config)
		want  string // prefix of the error; "" valid
	}{
		{"defaults", func(*Config) {}, ""},
		{"http", func(cfg *Config) { cfg.HTTP.DropHeaders = nil }, "http: drop_headers"},
		{"http json", func(cfg *Config) { cfg.HTTP.JSON.MaxItems = -1 }, "http: "},
		{"aria", func(cfg *Config) { cfg.ARIA.Head = cfg.ARIA.MaxItems }, "aria: head and tail"},
		{"search", func(cfg *Config) { cfg.Search.MaxLinks = 0 }, "search: max_links"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewFactory().DefaultConfig().(*Config)
			tt.spoil(cfg)
			err := cfg.Validate()
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Fatalf("err = %v, want prefix %q", err, tt.want)
			}
		})
	}
}
