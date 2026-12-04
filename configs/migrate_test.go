package configs

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// migrated runs Migrate over a YAML document and returns the result in one canonical form.
func migrated(t *testing.T, data string) (out string, renamed []string, err error) {
	t.Helper()
	doc := parsed(t, data)
	renamed, err = Migrate(doc.Content[0])
	return canonical(t, doc), renamed, err
}

func parsed(t *testing.T, data string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(data), &doc); err != nil {
		t.Fatal(err)
	}
	return &doc
}

func canonical(t *testing.T, doc *yaml.Node) string {
	t.Helper()
	var value any
	if err := doc.Decode(&value); err != nil {
		t.Fatal(err)
	}
	out, err := yaml.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestMigrate(t *testing.T) {
	tests := []struct {
		name, in, want string // want "" : unchanged
		err            string
	}{
		{name: "html", in: "optimizers: { html: { links: false } }", want: "optimizers: { web: { html: { links: false } } }"},
		{name: "http", in: "optimizers: { http: { links: false } }", want: "optimizers: { web: { http: { links: false } } }"},
		{name: "aria", in: "optimizers: { aria: { head: 2 } }", want: "optimizers: { web: { aria: { head: 2 } } }"},
		{name: "websearch becomes search", in: "optimizers: { websearch: { max_links: 3 } }", want: "optimizers: { web: { search: { max_links: 3 } } }"},
		{name: "named instance", in: "optimizers: { html/x: { links: false } }", want: "optimizers: { web/x: { html: { links: false } } }"},
		{name: "two ids of one name merge", in: "optimizers: { html/x: { links: false }, grep: { max_files: 1 }, aria/x: { head: 2 } }",
			want: "optimizers: { grep: { max_files: 1 }, web/x: { html: { links: false }, aria: { head: 2 } } }"},
		{name: "joins an existing web entry", in: "optimizers: { web: { aria: { head: 2 } }, html: { links: false } }",
			want: "optimizers: { web: { aria: { head: 2 }, html: { links: false } } }"},
		{name: "empty web entry takes the dialect", in: "optimizers: { web: , html: { links: false } }",
			want: "optimizers: { web: { html: { links: false } } }"},
		{name: "empty web dialect takes the old settings", in: "optimizers: { web: { html: }, html: { links: false } }",
			want: "optimizers: { web: { html: { links: false } } }"},
		{name: "router default deduped at the first position", in: "router: { default: [git, http, html, doc, aria, web, websearch, doc] }",
			want: "router: { default: [git, web, doc, doc] }"},
		{name: "routes", in: "router: { routes: [{ name: a, optimizers: [html/x, aria/x, git] }, { name: b, optimizers: [websearch] }] }",
			want: "router: { routes: [{ name: a, optimizers: [web/x, git] }, { name: b, optimizers: [web] }] }"},
		{name: "pipelines", in: "pipelines: { cli: { receivers: [stdin], optimizers: [html, http] } }",
			want: "pipelines: { cli: { receivers: [stdin], optimizers: [web] } }"},
		{name: "pipeline router", in: "pipelines: { cli: { router: { default: [aria], routes: [{ optimizers: [http, html] }] } } }",
			want: "pipelines: { cli: { router: { default: [web], routes: [{ optimizers: [web] }] } } }"},
		{name: "null entry dropped", in: "optimizers: { html: , grep: { max_files: 1 } }", want: "optimizers: { grep: { max_files: 1 } }"},
		{name: "old and new set the same dialect key", in: "optimizers: { web: { html: { links: true } }, html: { links: false } }",
			err: "optimizers.html"},
		{name: "one list, two web instances", in: "router: { default: [html/x, aria] }", err: "define one optimizers.web/<name>"},
		{name: "one list, old and new instance", in: "router: { default: [web/y, html/x] }", err: "define one optimizers.web/<name>"},
		{name: "match attrs value is not an id", in: "router: { routes: [{ match: { attrs: { scheme: http } }, optimizers: [git] }] }"},
		{name: "no old ids", in: "optimizers: { web: { html: { links: false } }, web/x: {} }\nrouter: { default: [web, web/x] }\nfilters: { detect: { edit_safe: [html] } }"},
		{name: "empty file parts", in: "optimizers:\nrouter:\npipelines: { cli: }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, renamed, err := migrated(t, tt.in)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want it to say %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if want == "" {
				want = tt.in
			}
			if w := canonical(t, parsed(t, want)); out != w {
				t.Errorf("got:\n%s\nwant:\n%s", out, w)
			}
			if (len(renamed) > 0) != (tt.want != "") {
				t.Errorf("renamed %q", renamed)
			}
		})
	}
}

func TestMigrateNamesWhatItRenamed(t *testing.T) {
	_, renamed, err := migrated(t, "optimizers: { websearch/x: { max_links: 3 } }\nrouter: { default: [websearch/x] }")
	want := []string{"optimizers.websearch/x to optimizers.web/x.search", "router.default: websearch/x to web/x"}
	if err != nil || !slices.Equal(renamed, want) {
		t.Fatalf("renamed %q, %v; want %q", renamed, err, want)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	doc := parsed(t, "optimizers: { html: { links: false } }\nrouter: { default: [html, aria] }")
	if renamed, err := Migrate(doc.Content[0]); err != nil || len(renamed) == 0 {
		t.Fatalf("renamed %q, %v", renamed, err)
	}
	if renamed, err := Migrate(doc.Content[0]); err != nil || len(renamed) != 0 {
		t.Errorf("second run renamed %q, %v", renamed, err)
	}
	if renamed, err := Migrate(parsed(t, string(Default)).Content[0]); err != nil || len(renamed) != 0 {
		t.Errorf("the defaults renamed %q, %v", renamed, err)
	}
}

// webSettings is what a merged config says about the web engine.
type webSettings struct {
	Optimizers map[string]struct {
		HTML   struct{ Links bool }
		Search struct {
			MaxLinks int `yaml:"max_links"`
		}
		ARIA struct{ Head, Tail int }
	}
	Router struct{ Default []string }
}

func TestOverlayMigratesOldKeys(t *testing.T) {
	user := "optimizers:\n  html: { links: false }\n  websearch: { max_links: 3 }\nrouter:\n  default: [git, http, html, aria, websearch]\n"
	merged, err := Overlay(Default, []byte(user))
	if err != nil {
		t.Fatal(err)
	}
	project := "optimizers:\n  websearch: { max_links: 5 }\n  aria: { head: 2 }\n"
	layered, err := Overlay(merged, []byte(project))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name           string
		data           []byte
		maxLinks, head int
	}{
		{"user file over the defaults", merged, 3, 10},
		{"a second layer wins", layered, 5, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got webSettings
			if err := yaml.Unmarshal(tt.data, &got); err != nil {
				t.Fatal(err)
			}
			web := got.Optimizers["web"]
			if web.HTML.Links || web.Search.MaxLinks != tt.maxLinks || web.ARIA.Head != tt.head || web.ARIA.Tail != 4 {
				t.Errorf("web = %+v", web)
			}
			for _, old := range []string{"html", "http", "aria", "websearch"} {
				if _, ok := got.Optimizers[old]; ok {
					t.Errorf("%s still defined", old)
				}
			}
			if !slices.Equal(got.Router.Default, []string{"git", "web"}) {
				t.Errorf("router.default = %q", got.Router.Default)
			}
		})
	}
}

func TestOverlayRefusesAmbiguousOldKeys(t *testing.T) {
	if _, err := Overlay(Default, []byte("router: { default: [html/x, aria] }\n")); err == nil || !strings.Contains(err.Error(), "web/<name>") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnknownNamesOldKeyTypoByNewPath(t *testing.T) {
	got := Unknown([]byte("optimizers:\n  html: { linkz: false }\n"))
	if want := []string{"optimizers.web.html.linkz"}; !slices.Equal(got, want) {
		t.Fatalf("Unknown = %q, want %q", got, want)
	}
}

// A file Migrate refuses is left to Overlay, whose error says how to fix it;
// "not a setting" would send the user to an upgrade that fails too.
func TestUnknownLeavesRefusedFileToOverlay(t *testing.T) {
	if got := Unknown([]byte("optimizers:\n  web: { html: { links: true } }\n  html: { links: false }\n")); len(got) != 0 {
		t.Fatalf("Unknown = %q", got)
	}
}

func TestMigrateOverrides(t *testing.T) {
	tests := []struct {
		name               string
		set, only, disable []string
		wantSet, wantOnly  []string
		wantDisable        []string
	}{
		{name: "none"},
		{name: "set prefixes",
			set:     []string{"optimizers.html.links=false", "optimizers.websearch/x.max_links=3", "optimizers.aria={head: 1}"},
			wantSet: []string{"optimizers.web.html.links=false", "optimizers.web/x.search.max_links=3", "optimizers.web.aria={head: 1}"}},
		{name: "other sets untouched",
			set:     []string{"optimizers.grep.max_files=1", "router.default=[git]", "optimizers.httpx.a=1", "bad", "optimizers.web.html.links=optimizers.html"},
			wantSet: []string{"optimizers.grep.max_files=1", "router.default=[git]", "optimizers.httpx.a=1", "bad", "optimizers.web.html.links=optimizers.html"}},
		{name: "only and disable deduped",
			only: []string{"http", "git", "html", "web"}, disable: []string{"aria/x", "websearch/x"},
			wantOnly: []string{"web", "git"}, wantDisable: []string{"web/x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, only, disable := MigrateOverrides(tt.set, tt.only, tt.disable)
			if !slices.Equal(set, tt.wantSet) || !slices.Equal(only, tt.wantOnly) || !slices.Equal(disable, tt.wantDisable) {
				t.Errorf("got %q %q %q, want %q %q %q", set, only, disable, tt.wantSet, tt.wantOnly, tt.wantDisable)
			}
		})
	}
}
