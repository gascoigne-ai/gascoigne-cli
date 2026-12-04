package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/configs"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

// oldWebConfig sets the web optimizers by the ids they had before they merged.
const oldWebConfig = `optimizers:
  html: { links: false }
  websearch/few: { max_links: 3 }
router:
  default: [http, html, aria, websearch, doc]
  routes:
    - { name: few, match: { attrs: { level: few } }, optimizers: [websearch/few] }
`

// runCli optimizes the HTML page fixture with a service built from the flags.
func runCli(t *testing.T, page string, args ...string) string {
	t.Helper()
	run := &common{attrs: attrFlag{}}
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	run.register(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	svc, err := run.start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(t.Context())
	pipeline, ok := svc.Pipeline("cli")
	if !ok {
		t.Fatal("no pipeline cli")
	}
	input := payload.New(payload.ToolResult, page)
	input.Attrs["mime"] = "text/html"
	out, err := pipeline.Optimize(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	return out.Text()
}

// webPage is a real page, read before a test leaves the package directory.
func webPage(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "eval", "html", "go-dev-blog.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pageLink is a markdown link of the page, pageTag markup only the raw page has.
const (
	pageLink = "](https://github.com/golang/go/discu"
	pageTag  = "<a href="
)

func TestOldWebKeysLoad(t *testing.T) {
	tests := []struct{ name, user, project string }{
		{name: "user config", user: oldWebConfig},
		{name: "project config", project: oldWebConfig},
	}
	page := webPage(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := sandbox(t)
			t.Setenv("GASCOIGNE_CONFIG", "")
			t.Setenv("GASCOIGNE_SERVER", "off")
			if tt.user != "" {
				dir, err := os.UserConfigDir()
				if err != nil || !strings.HasPrefix(dir, home) {
					t.Fatalf("config dir %s, %v", dir, err)
				}
				write(t, filepath.Join(dir, "gascoigne", "config.yaml"), tt.user)
			}
			if tt.project != "" {
				write(t, projectConfigName, tt.project)
			}
			data, err := (&common{project: true}).configData()
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := cfg.Optimizers["web/few"]; !ok {
				t.Error("web/few not defined")
			}
			run := &common{attrs: attrFlag{}, project: true}
			svc, err := run.start(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			if tt.user != "" {
				got := runCli(t, page)
				if len(got) >= len(page) || strings.Contains(got, pageLink) {
					t.Errorf("html links: false not applied (%d of %d bytes)", len(got), len(page))
				}
			}
		})
	}
}

func TestOldWebOverrides(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		args  []string
		check func(page, got string) bool
	}{
		{name: "defaults keep links", check: func(_, got string) bool { return strings.Contains(got, pageLink) }},
		{name: "-disable html", args: []string{"-disable", "html"},
			check: func(_, got string) bool { return strings.Contains(got, pageTag) }},
		{name: "GASCOIGNE_DISABLE", env: map[string]string{"GASCOIGNE_DISABLE": "aria"},
			check: func(_, got string) bool { return strings.Contains(got, pageTag) }},
		{name: "-only old ids", args: []string{"-only", "html,http"},
			check: func(page, got string) bool { return len(got) < len(page) && strings.Contains(got, pageLink) }},
		{name: "-set optimizers.html.links=false", args: []string{"-set", "optimizers.html.links=false"},
			check: func(page, got string) bool { return len(got) < len(page) && !strings.Contains(got, pageLink) }},
		{name: "GASCOIGNE_SET", env: map[string]string{"GASCOIGNE_SET": "optimizers.html.links=false"},
			check: func(page, got string) bool { return len(got) < len(page) && !strings.Contains(got, pageLink) }},
	}
	page := webPage(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sandbox(t)
			t.Setenv("GASCOIGNE_CONFIG", "")
			t.Setenv("GASCOIGNE_SERVER", "off")
			for _, key := range []string{"GASCOIGNE_SET", "GASCOIGNE_ONLY", "GASCOIGNE_DISABLE"} {
				t.Setenv(key, tt.env[key])
			}
			if got := runCli(t, page, tt.args...); !tt.check(page, got) {
				t.Errorf("unexpected output (%d of %d bytes):\n%.600s", len(got), len(page), got)
			}
		})
	}
}

func TestUpgradeRenamesOldWebKeys(t *testing.T) {
	sandbox(t)
	path := userConfig(t, oldWebConfig)
	_, renamed, dropped, err := upgradeConfig([]byte(oldWebConfig))
	if err != nil || len(dropped) != 0 || len(renamed) != 4 {
		t.Fatalf("renamed %q, dropped %q, %v", renamed, dropped, err)
	}
	out := capture(t, func() {
		if err := upgradeCmd(""); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "renamed optimizers.html to optimizers.web.html") {
		t.Errorf("output does not name the rename:\n%s", out)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	kept := strings.TrimPrefix(string(got), string(configs.User))
	if !strings.Contains(kept, "web/few:") || strings.Contains(kept, "websearch") {
		t.Errorf("upgraded settings:\n%s", kept)
	}
	if old, err := os.ReadFile(path + ".bak"); err != nil || string(old) != oldWebConfig {
		t.Errorf("backup = %q, %v", old, err)
	}
	if _, err := configData(""); err != nil {
		t.Errorf("upgraded config does not load: %v", err)
	}
}
