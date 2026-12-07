// Command gascoigne optimizes what LLM agents read: CLI output, tool results, API traffic.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/configs"
	"github.com/gascoigne-ai/gascoigne-cli/extension/ledger"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/internal/mcptool"
	"github.com/gascoigne-ai/gascoigne-cli/internal/registry"
	"github.com/gascoigne-ai/gascoigne-cli/internal/service"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
	"github.com/gascoigne-ai/gascoigne-cli/receiver/execreceiver"
	"github.com/gascoigne-ai/gascoigne-cli/receiver/mcpproxyreceiver"
	"github.com/gascoigne-ai/gascoigne-cli/receiver/mcpreceiver"
)

func main() {
	if len(os.Args) < 2 {
		printOverview(os.Stderr)
		os.Exit(2)
	}
	name := os.Args[1]
	switch name {
	case "-h", "-help", "--help":
		name = "help"
	case "-v", "-version", "--version":
		name = "version"
	}
	cmd, ok := lookup(name)
	if !ok {
		fmt.Fprintln(os.Stderr, "gascoigne:", unknownCommand(name))
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	installPricing()
	err := cmd.run(ctx, os.Args[2:])
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	if code, ok := errors.AsType[exitCode](err); ok {
		os.Exit(int(code))
	}
	fmt.Fprintln(os.Stderr, "gascoigne:", err)
	os.Exit(1)
}

// common holds flags shared by commands that build the service.
type common struct {
	config  string
	verbose bool
	attrs   attrFlag
	sets    listFlag
	only    string
	disable string
	session string
	agent   string
	model   string
	// server: this command optimizes for an agent or user, so it makes sure
	// the background server (dashboard) runs.
	server bool
	// bridge: a long-lived MCP process, which must stay small: its pipeline
	// runs on the background server only (see forward).
	bridge bool
	// restart starts the background server for a bridge; nil means ensureServer.
	restart func(ctx context.Context, addr, ledgerPath string) error
	// useServer: payloads go to the background server's warm pipeline when
	// it serves this build and ledger; else (or when it fails) the pipeline
	// is built here.
	useServer bool
	// plain: the config as the files and -set say it, without what the
	// experimental settings switch on (eval must not depend on the user's choices).
	plain bool
	// project: the repo's .gascoigne.yaml (cwd up to the git root) is laid
	// over the user's config (exec, hook).
	project bool
	// pipeline, when set, is the only one this run builds: a remote run has
	// no ledger for the other pipelines' receivers (MCP) to start with.
	pipeline string
	// factories replace the built-in factory of the same kind and type, to give
	// a receiver the inputs of this run (the command to run, the identity).
	factories []component.Factory
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.config, "config", "", "config `file` (default: $GASCOIGNE_CONFIG, $XDG_CONFIG_HOME/gascoigne/config.yaml, built-in)")
	fs.BoolVar(&c.verbose, "v", false, "debug logs to stderr")
	c.attrs = attrFlag{}
	fs.Var(c.attrs, "attr", "payload attribute `k=v` (repeatable), e.g. -attr cmd='git status'")
	fs.Var(&c.sets, "set", "config override `path=yaml` (repeatable, after $GASCOIGNE_SET), e.g. -set optimizers.grep.max_per_file=50")
	fs.StringVar(&c.only, "only", "", "run only these optimizers, a comma `list` (default $GASCOIGNE_ONLY)")
	fs.StringVar(&c.disable, "disable", "", "skip these optimizers, a comma `list` (default $GASCOIGNE_DISABLE)")
	fs.StringVar(&c.session, "session", "", "agent session `id` for stats (default $GASCOIGNE_SESSION)")
	fs.StringVar(&c.agent, "agent", "", "agent `name` for stats, e.g. claude-code (default $GASCOIGNE_AGENT; MCP: client name)")
	fs.StringVar(&c.model, "model", "", "LLM `model` the output is for (default $GASCOIGNE_MODEL)")
}

// identity is session, agent and model from flags, else env.
func (c *common) identity() mcptool.Identity {
	return mcptool.Identity{
		Session: c.sessionID(),
		Agent:   cmp.Or(c.agent, os.Getenv("GASCOIGNE_AGENT")),
		Model:   cmp.Or(c.model, os.Getenv("GASCOIGNE_MODEL")),
	}
}

func (c *common) sessionID() string { return cmp.Or(c.session, os.Getenv("GASCOIGNE_SESSION")) }

// overrides merges env (per agent, set once in its environment) with flags (per run).
func (c *common) overrides() config.Overrides {
	set, only, disable := configs.MigrateOverrides(
		append(splitList(os.Getenv("GASCOIGNE_SET"), ";\n"), c.sets...),
		splitList(cmp.Or(c.only, os.Getenv("GASCOIGNE_ONLY")), ","),
		splitList(cmp.Or(c.disable, os.Getenv("GASCOIGNE_DISABLE")), ","))
	return config.Overrides{Set: set, Only: only, Disable: disable}
}

func splitList(text, seps string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(text, func(char rune) bool { return strings.ContainsRune(seps, char) }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

type listFlag []string

func (l *listFlag) String() string         { return strings.Join(*l, " ") }
func (l *listFlag) Set(value string) error { *l = append(*l, value); return nil }

// start builds and starts the service; callers must Shutdown it.
func (c *common) start(ctx context.Context) (*service.Service, error) {
	data, err := c.configData()
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseWith(data, c.overrides())
	if err != nil {
		return nil, err
	}
	if pc, ok := cfg.Pipelines[c.pipeline]; ok {
		cfg.Pipelines = map[string]config.Pipeline{c.pipeline: pc}
	}
	level := slog.LevelWarn
	if c.verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	id := c.identity()
	for k, v := range map[string]string{payload.AttrSession: id.Session, payload.AttrAgent: id.Agent, payload.AttrModel: id.Model} {
		if v != "" {
			c.attrs[k] = v
		}
	}
	opts := service.Options{Logger: log, Attrs: c.attrs}
	if c.useServer || c.bridge {
		opts.Remote = c.remote(data, cfg, log)
		opts.KeepExtensions = c.bridge
	}
	svc, err := service.New(ctx, cfg, withFactories(registry.Factories(), c.factories), opts)
	if err != nil {
		return nil, err
	}
	if err := svc.Start(ctx); err != nil {
		return svc, err
	}
	if l, ok := svc.Ledger().(*ledger.Ledger); ok && c.server && !ledger.InMemory(l.Path()) {
		// A memory ledger is private to this process: a server could not share it.
		// Never fails the command: the dashboard is a convenience.
		if err := ensureServer(ctx, serverAddr(), l.Path(), false); err != nil {
			log.Debug("server not started", "err", err)
		}
	}
	return svc, nil
}

// withFactories returns base with each factory of replacements put in place of
// the one of the same kind and type.
func withFactories(base, replacements []component.Factory) []component.Factory {
	out := slices.Clone(base)
	for _, repl := range replacements {
		i := slices.IndexFunc(out, func(built component.Factory) bool { return built.Kind() == repl.Kind() && built.Type() == repl.Type() })
		if i < 0 {
			out = append(out, repl)
			continue
		}
		out[i] = repl
	}
	return out
}

// configData is the config this run uses.
func (c *common) configData() ([]byte, error) {
	if c.plain {
		return configFile(c.config)
	}
	data, err := configData(c.config)
	if err != nil || !c.project {
		return data, err
	}
	return withProject(data)
}

func (c *common) load() (*config.Config, error) {
	data, err := c.configData()
	if err != nil {
		return nil, err
	}
	return config.ParseWith(data, c.overrides())
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type attrFlag map[string]string

func (a attrFlag) String() string { return fmt.Sprint(map[string]string(a)) }

func (a attrFlag) Set(value string) error {
	k, v, ok := strings.Cut(value, "=")
	if !ok || k == "" {
		return fmt.Errorf("want k=v, got %q", value)
	}
	a[k] = v
	return nil
}

func cmdRun(ctx context.Context, args []string) error {
	var c common
	fs := newFlags("run")
	c.register(fs)
	raw := fs.Bool("raw", false, "bypass optimization, output verbatim")
	pipeline := fs.String("pipeline", "cli", "`pipeline` to run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *raw {
		c.attrs[payload.AttrRaw] = "true"
	}
	c.useServer, c.pipeline = true, *pipeline
	svc, err := c.start(ctx)
	if err != nil {
		return err
	}
	return errors.Join(svc.Run(ctx, *pipeline), svc.Shutdown(context.WithoutCancel(ctx)))
}

// exitCode makes main exit with the wrapped command's status.
type exitCode int

func (c exitCode) Error() string { return fmt.Sprintf("exit status %d", int(c)) }

func cmdExec(ctx context.Context, args []string) error {
	var c common
	fs := newFlags("exec")
	c.register(fs)
	raw := fs.Bool("raw", false, "bypass optimization, output verbatim")
	pipeline := fs.String("pipeline", "exec", "`pipeline` to run")
	watch := fs.Bool("watch", false, "the command rebuilds until stopped (tsc -w, webpack --watch): print each cycle as it ends")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("exec: want a command: gascoigne exec [flags] -- cmd args...")
	}
	if *raw {
		c.attrs[payload.AttrRaw] = "true"
	}
	c.server, c.useServer, c.project, c.pipeline = true, true, true, *pipeline
	inv := &execreceiver.Invocation{Args: fs.Args(), Watch: *watch}
	c.factories = []component.Factory{execreceiver.NewFactory(execreceiver.WithInvocation(inv))}
	svc, err := c.start(ctx)
	if err != nil {
		return err
	}
	runErr := svc.Run(ctx, *pipeline)
	if err := errors.Join(runErr, svc.Shutdown(context.WithoutCancel(ctx))); err != nil {
		fmt.Fprintln(os.Stderr, "gascoigne:", err)
	}
	if inv.ExitCode != 0 || runErr != nil {
		return exitCode(max(inv.ExitCode, 1))
	}
	return nil
}

func cmdMCP(ctx context.Context, args []string) error {
	return serve(ctx, "mcp", args, nil, func(_ []string, id mcptool.Identity) []component.Factory {
		return []component.Factory{mcpreceiver.NewFactory(mcpreceiver.WithIdentity(id))}
	})
}

func cmdMCPProxy(ctx context.Context, args []string) error {
	var remote mcpproxyreceiver.Remote
	register := func(fs *flag.FlagSet) {
		fs.StringVar(&remote.URL, "url", "", "proxy the remote MCP server at this `url` (streamable HTTP) instead of a command")
		fs.BoolVar(&remote.SSE, "sse", false, "with -url: the server speaks legacy SSE")
		fs.BoolVar(&remote.Auto, "auto", false, "with -url: try streamable HTTP, then SSE (the agent config named no transport)")
		fs.Func("header", "with -url: send `\"Name: value\"` with every request (repeatable)", func(header string) error {
			name, value, ok := strings.Cut(header, ":")
			if !ok {
				return fmt.Errorf("header %q is not \"Name: value\"", header)
			}
			if remote.Headers == nil {
				remote.Headers = map[string]string{}
			}
			remote.Headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
			return nil
		})
	}
	return serve(ctx, "mcp-proxy", args, register, func(command []string, id mcptool.Identity) []component.Factory {
		opts := []mcpproxyreceiver.Option{mcpproxyreceiver.WithIdentity(id), mcpproxyreceiver.WithLazy(lazyChoices()), mcpproxyreceiver.WithRules(savedRules())}
		if remote.URL != "" {
			remote.Store, remote.Login = authStore(), remoteLogin
			opts = append(opts, mcpproxyreceiver.WithRemote(remote))
		} else {
			opts = append(opts, mcpproxyreceiver.WithCommand(command))
		}
		return []component.Factory{mcpproxyreceiver.NewFactory(opts...)}
	})
}

// savedRules are the rules set on the review page, by server id; GASCOIGNE_MCP_LAZY=off
// ignores them with the lazy choices.
func savedRules() map[string][]mcpproxyreceiver.Rule {
	if envOff("GASCOIGNE_MCP_LAZY") {
		return nil
	}
	return readPrefs().MCPRules
}

// lazyChoices are the tools to load on request, by server id. GASCOIGNE_MCP_LAZY=off
// ignores them for a run, without touching the saved choices.
func lazyChoices() map[string][]string {
	if envOff("GASCOIGNE_MCP_LAZY") {
		return nil
	}
	return readPrefs().LazyTools
}

// serve runs one long-lived pipeline; with returns the receiver factories that carry the per-run
// input, from the positional args and the identity.
func serve(ctx context.Context, pipeline string, args []string, register func(*flag.FlagSet), with func([]string, mcptool.Identity) []component.Factory) error {
	var c common
	fs := newFlags(pipeline)
	c.register(fs)
	if register != nil {
		register(fs)
	}
	name := fs.String("pipeline", pipeline, "`pipeline` to run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c.server, c.bridge, c.pipeline = true, true, *name
	c.factories = with(fs.Args(), c.identity())
	svc, err := c.start(ctx)
	if err != nil {
		return err
	}
	return errors.Join(svc.Run(ctx, *name), svc.Shutdown(context.WithoutCancel(ctx)))
}

func cmdConfig(_ context.Context, args []string) error {
	var c common
	fs := newFlags("config")
	c.register(fs)
	upgrade := fs.Bool("upgrade", false, "rewrite the config file on this version's template, keeping your settings (old file: .bak)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *upgrade {
		return upgradeCmd(c.config)
	}
	cfg, err := c.load()
	if err != nil {
		return err
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(out)
	return err
}

func cmdShow(_ context.Context, args []string) error {
	fs := newFlags("show")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("show: want <file>[:symbol]")
	}
	path, symbol := fs.Arg(0), ""
	if i := strings.LastIndexByte(path, ':'); i > 0 {
		if _, err := os.Stat(path); err != nil {
			path, symbol = path[:i], path[i+1:]
		}
	}
	text, err := mcptool.Show(path, symbol)
	if err != nil {
		return err
	}
	_, err = io.WriteString(os.Stdout, text)
	return err
}
