package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/configs"
	"github.com/gascoigne-ai/gascoigne-cli/extension/ledger"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/internal/service"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
	"github.com/gascoigne-ai/gascoigne-cli/receiver/hookreceiver"
)

func TestProcessEnv(t *testing.T) {
	tests := []struct {
		env  []string
		want bool
	}{
		{[]string{"HOME=/home/user", "GASCOIGNE_AGENT=claude", "GASCOIGNE_SET=a=1"}, false},
		{[]string{"GASCOIGNE_RAW="}, false},
		{[]string{"GASCOIGNE_RAW=1"}, true},
		{[]string{"GASCOIGNE_CAT_MODE=full"}, true},
		{[]string{"GASCOIGNE_LEDGER=/tmp/l.db"}, true},
	}
	for _, tt := range tests {
		if got := processEnv(tt.env); got != tt.want {
			t.Errorf("processEnv(%q) = %v, want %v", tt.env, got, tt.want)
		}
	}
}

func TestServerEnv(t *testing.T) {
	got := serverEnv([]string{"HOME=/home/user", "GASCOIGNE_RAW=1", "GASCOIGNE_AGENT=claude",
		"GASCOIGNE_LEDGER=/tmp/l.db", "GASCOIGNE_SERVER_ADDR=127.0.0.1:1",
		"GASCOIGNE_RELEASE_CHECK=off", "GASCOIGNE_RELEASE_URL=http://mirror/"})
	// The release notice settings belong to the server: an opt-out in the
	// user's shell must reach the process that makes the request.
	want := []string{"HOME=/home/user", "GASCOIGNE_LEDGER=/tmp/l.db", "GASCOIGNE_SERVER_ADDR=127.0.0.1:1",
		"GASCOIGNE_RELEASE_CHECK=off", "GASCOIGNE_RELEASE_URL=http://mirror/"}
	if !slices.Equal(got, want) {
		t.Fatalf("serverEnv = %q, want %q", got, want)
	}
}

// remoteSetup gives a config with its own ledger and a server on it whose
// requests are counted; build is what the server says it runs.
func remoteSetup(t *testing.T, build string) (cfgFile, ledgerFile string, hits *atomic.Int32) {
	t.Helper()
	for _, env := range []string{"GASCOIGNE_SERVER", "GASCOIGNE_LEDGER", "GASCOIGNE_RAW", "GASCOIGNE_CAT_MODE"} {
		t.Setenv(env, "")
	}
	dir := t.TempDir()
	ledgerFile = filepath.Join(dir, "l.db")
	cfgFile = filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("extensions: { ledger: { path: "+ledgerFile+" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hits = &atomic.Int32{}
	w := newWarm(context.Background(), build, ledgerFile)
	t.Cleanup(w.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		localOnly(w).ServeHTTP(rw, request)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GASCOIGNE_SERVER_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	return cfgFile, ledgerFile, hits
}

// hookRun optimizes text through the hook pipeline as the CLI does.
func hookRun(t *testing.T, cfgFile string) *payload.Payload {
	t.Helper()
	text, err := os.ReadFile("../../testdata/eval/go/test-panic-trace.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := &hookreceiver.Output{Text: string(text), Cmd: "go test ./..."}
	c := common{config: cfgFile, attrs: attrFlag{}, session: "s1", useServer: true, pipeline: "hook",
		factories: []component.Factory{hookreceiver.NewFactory(hookreceiver.WithOutput(out))}}
	svc, err := c.start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())
	if err := svc.Run(t.Context(), "hook"); err != nil {
		t.Fatal(err)
	}
	if out.Result == nil || out.Result.Attrs[payload.AttrRawID] == "" {
		t.Fatalf("not optimized: %+v", out.Result)
	}
	return out.Result
}

func TestRemoteOptimizes(t *testing.T) {
	tests := []struct {
		name     string
		build    string
		env      string
		wantHits int32
	}{
		{"served", build(), "", 1},
		{"other build: optimized here", "old", "", 1},
		{"process env: never asks", build(), "GASCOIGNE_CAT_MODE=clean", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfgFile, ledgerFile, hits := remoteSetup(t, tt.build)
			if k, v, ok := strings.Cut(tt.env, "="); ok {
				t.Setenv(k, v)
			}
			hookRun(t, cfgFile)
			if hits.Load() != tt.wantHits {
				t.Fatalf("server got %d requests, want %d", hits.Load(), tt.wantHits)
			}
			// Either way the run is recorded once, in the config's ledger.
			if n := countEvents(t, ledgerFile); n != 1 {
				t.Fatalf("%d events recorded, want 1", n)
			}
		})
	}
}

func TestRemoteWithoutServer(t *testing.T) {
	cfgFile, ledgerFile, _ := remoteSetup(t, build())
	t.Setenv("GASCOIGNE_SERVER_ADDR", "127.0.0.1:1") // nothing listens
	hookRun(t, cfgFile)
	if n := countEvents(t, ledgerFile); n != 1 {
		t.Fatalf("%d events recorded, want 1", n)
	}
}

// bridgeRemote is the pipeline call of a long-lived MCP process, restart
// standing in for starting the background server.
func bridgeRemote(t *testing.T, cfgFile string, restart func()) (service.Remote, *int) {
	t.Helper()
	restarts := new(int)
	c := common{config: cfgFile, attrs: attrFlag{}, bridge: true,
		restart: func(context.Context, string, string) error {
			*restarts++
			restart()
			return nil
		}}
	data, err := c.configData()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseWith(data, c.overrides())
	if err != nil {
		t.Fatal(err)
	}
	return c.remote(data, cfg, slog.New(slog.DiscardHandler)), restarts
}

func TestBridgeRunsThePipelineOnTheServerOnly(t *testing.T) {
	text, err := os.ReadFile("../../testdata/eval/go/test-panic-trace.txt")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		build     string
		down      bool // nothing listens until restarted
		env       string
		optimized bool
		restarts  int
		hits      int32
	}{
		{name: "served", build: build(), optimized: true, hits: 1},
		{name: "server down: restarted and retried", build: build(), down: true, optimized: true, restarts: 1, hits: 1},
		{name: "refused twice: passed through", build: "old", restarts: 1, hits: 2},
		{name: "the bridge's own settings stay remote", build: build(), env: "GASCOIGNE_MCP_LAZY=off", optimized: true, hits: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfgFile, ledgerFile, hits := remoteSetup(t, tt.build)
			addr := os.Getenv("GASCOIGNE_SERVER_ADDR")
			if tt.down {
				t.Setenv("GASCOIGNE_SERVER_ADDR", "127.0.0.1:1")
			}
			if k, v, ok := strings.Cut(tt.env, "="); ok {
				t.Setenv(k, v)
			}
			remote, restarts := bridgeRemote(t, cfgFile, func() { os.Setenv("GASCOIGNE_SERVER_ADDR", addr) })
			if remote == nil {
				t.Fatal("bridge builds the pipeline itself")
			}
			input := payload.New(payload.ToolResult, string(text))
			input.Set(payload.AttrCmd, "go test ./...")
			out, err := remote(t.Context(), "mcp", input)
			if err != nil {
				t.Fatal(err)
			}
			if got := out.Attrs[payload.AttrRawID] != ""; got != tt.optimized {
				t.Fatalf("optimized = %v, want %v: %+v", got, tt.optimized, out.Attrs)
			}
			if !tt.optimized && out.Blocks[0].Text != string(text) {
				t.Fatal("passed through but changed")
			}
			if *restarts != tt.restarts || hits.Load() != tt.hits {
				t.Fatalf("restarts %d hits %d, want %d and %d", *restarts, hits.Load(), tt.restarts, tt.hits)
			}
			want := 0
			if tt.optimized {
				want = 1
			} else {
				// A server that just refused is not restarted again for each result.
				if _, err := remote(t.Context(), "mcp", input.Clone()); err != nil {
					t.Fatal(err)
				}
				if *restarts != tt.restarts {
					t.Fatalf("restarted %d times, want %d", *restarts, tt.restarts)
				}
			}
			if n := countEvents(t, ledgerFile); n != want {
				t.Fatalf("%d events recorded, want %d", n, want)
			}
		})
	}
}

func countEvents(t *testing.T, ledgerFile string) int {
	t.Helper()
	l := ledger.New(&ledger.Config{Path: ledgerFile})
	if err := l.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	defer l.Shutdown(context.Background())
	entries, err := l.Recent(t.Context(), component.StatsQuery{}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestWarmRefusesForeignLedgerBeforeCreatingIt(t *testing.T) {
	dir := t.TempDir()
	foreign := filepath.Join(dir, "sub", "evil.db")
	w := newWarm(t.Context(), "b", filepath.Join(dir, "own.db"))
	defer w.Close()
	_, err := w.service(optimizeRequest{Config: string(configs.Default), Overrides: config.Overrides{Set: []string{"extensions.ledger.path=" + foreign}}})
	if err == nil || !strings.Contains(err.Error(), "another ledger") {
		t.Fatalf("want another ledger error, got %v", err)
	}
	if _, err := os.Stat(filepath.Dir(foreign)); !os.IsNotExist(err) {
		t.Fatalf("foreign ledger dir was created: %v", err)
	}
}
