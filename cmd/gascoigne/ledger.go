package main

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/extension/ledger"
	"github.com/gascoigne-ai/gascoigne-cli/internal/cost"
	"github.com/gascoigne-ai/gascoigne-cli/internal/mcptool"
	"github.com/gascoigne-ai/gascoigne-cli/tokens"
)

// withLedger parses flags, starts the service and hands the ledger to fn.
func withLedger(ctx context.Context, name string, args []string, nargs int, flags func(*flag.FlagSet),
	fn func(store *ledger.Ledger, shared *common, args []string) error) error {
	var c common
	fs := newFlags(name)
	c.register(fs)
	if flags != nil {
		flags(fs)
	}
	// Flags may follow arguments too: agents append them to a copied hint
	// (gascoigne raw <id> -grep FAIL).
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(pos) != nargs {
		return fmt.Errorf("%s: want %d argument(s), got %d", name, nargs, len(pos))
	}
	svc, err := c.start(ctx)
	if err != nil {
		return err
	}
	defer svc.Shutdown(context.WithoutCancel(ctx))
	l, ok := svc.Ledger().(*ledger.Ledger)
	if !ok {
		return errors.New("no ledger extension configured")
	}
	return fn(l, &c, pos)
}

func cmdRaw(ctx context.Context, args []string) error {
	var sl mcptool.Slice
	return withLedger(ctx, "raw", args, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&sl.Lines, "lines", "", "only lines `a-b` (1-based, inclusive)")
		fs.StringVar(&sl.Grep, "grep", "", "only lines matching `regexp`, numbered")
		fs.StringVar(&sl.Query, "query", "", "only the lines best matching these `words`, numbered")
		fs.IntVar(&sl.Context, "C", 0, "lines of context around grep/query matches")
	}, func(store *ledger.Ledger, _ *common, args []string) error {
		text, err := mcptool.Original(ctx, store, args[0], sl)
		if err != nil {
			return err
		}
		_, err = io.WriteString(os.Stdout, rawHeader(text, sl.Partial())+text)
		return err
	})
}

// rawHeaderMin is the size in tokens from which a whole original gets a size header,
// so an agent that sees the cost can read part of it instead of all.
const rawHeaderMin = 2000

// rawHeader is one line ahead of a whole original over rawHeaderMin tokens. The text
// still follows in full, so nothing is withheld.
func rawHeader(text string, partial bool) string {
	if partial {
		return ""
	}
	n := tokens.Estimate(text)
	if n < rawHeaderMin {
		return ""
	}
	return fmt.Sprintf("[gascoigne: %d tokens; -grep RE, -lines A-B, -query WORDS read part]\n", n)
}

func cmdFail(ctx context.Context, args []string) error {
	var reason string
	return withLedger(ctx, "fail", args, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", string(component.ReasonManual), "failure `reason`")
	}, func(store *ledger.Ledger, _ *common, args []string) error {
		key := args[0]
		if !isKey(key) {
			k, _, err := store.GetRaw(ctx, key)
			if err != nil {
				return err
			}
			if k == "" {
				return fmt.Errorf("raw %s has no source key", key)
			}
			key = k
		}
		return store.MarkFailure(ctx, key, component.FailureReason(reason))
	})
}

func cmdForget(ctx context.Context, args []string) error {
	return withLedger(ctx, "forget", args, 1, nil, func(store *ledger.Ledger, _ *common, args []string) error {
		return store.Forget(ctx, args[0])
	})
}

func isKey(text string) bool {
	for _, prefix := range []string{"file:", "cmd:", "tool:"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// gainOptions holds the flags of gain.
type gainOptions struct {
	failures bool
	refetch  bool
	by       string
	all      bool
	asJSON   bool
	oneline  bool
	asCSV    bool
	color    string
	since    string
	pipeline string
	rereads  float64
	view     gainViewFlags
}

func cmdGain(ctx context.Context, args []string) error {
	var opts gainOptions
	return withLedger(ctx, "gain", args, 0, opts.register, func(store *ledger.Ledger, shared *common, _ []string) error {
		return opts.run(ctx, store, shared)
	})
}

func (opts *gainOptions) register(fs *flag.FlagSet) {
	fs.BoolVar(&opts.failures, "failures", false, "list sources that optimized badly")
	fs.BoolVar(&opts.refetch, "refetch", false, "per optimizer family, how often the original was fetched after an optimized result (what makes the history filter go gentle)")
	fs.StringVar(&opts.by, "by", "", "one `grouping` instead of the overview: day, week, month, agent, model, session, command, optimizer, family, dialect, outcome, reason, route, pipeline, type")
	fs.StringVar(&opts.pipeline, "pipeline", "", "only runs of these pipelines, `NAME[,NAME]` (exec, hook, mcp, proxy, cli, eval); rolled-up history has none")
	fs.BoolVar(&opts.all, "all", false, "ignore session/agent/model from $GASCOIGNE_* (flags still filter)")
	fs.StringVar(&opts.since, "since", "", "only the last `period`: 24h, 7d, 4w, 6mo")
	fs.BoolVar(&opts.asJSON, "json", false, "print JSON instead of a table")
	fs.BoolVar(&opts.asCSV, "csv", false, "print CSV (with -by or -failures) instead of a table")
	fs.BoolVar(&opts.oneline, "oneline", false, "print one line of totals, for a status line")
	fs.StringVar(&opts.color, "color", "auto", "`mode`: auto (terminal, no NO_COLOR), always or never")
	opts.view.register(fs)
	fs.Float64Var(&opts.rereads, "rereads", cost.AgentContext.Rereads, "later requests that read each tool result again, for the cost estimate (`n`; measured median 110)")
}

func (opts *gainOptions) run(ctx context.Context, store *ledger.Ledger, shared *common) error {
	if opts.asCSV && (opts.asJSON || opts.oneline || (opts.by == "" && !opts.failures)) {
		return errors.New("gain: -csv needs -by or -failures, and replaces -json and -oneline")
	}
	if opts.failures {
		return opts.printFailures(ctx, store)
	}
	query, err := opts.query(shared)
	if err != nil {
		return err
	}
	if opts.refetch {
		query.By, query.Session = component.ByFamilyOutcome, "" // all runs of the family, as the history filter reads them
		return printRefetch(ctx, os.Stdout, store, query)
	}
	pricing := cost.Context{Rereads: opts.rereads, Miss: cost.AgentContext.Miss}
	if opts.oneline {
		return printOneline(ctx, os.Stdout, store, query, pricing)
	}
	return opts.printReport(ctx, store, query, pricing)
}

func (opts *gainOptions) printFailures(ctx context.Context, store *ledger.Ledger) error {
	if opts.asJSON {
		return failuresJSON(ctx, store)
	}
	if opts.asCSV {
		return failuresCSV(ctx, os.Stdout, store)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	defer w.Flush()
	return printFailures(ctx, w, store, time.Now())
}

// query turns the filter flags and the caller's identity into a stats query.
func (opts *gainOptions) query(shared *common) (component.StatsQuery, error) {
	id := shared.identity()
	if opts.all {
		id = mcptool.Identity{Session: shared.session, Agent: shared.agent, Model: shared.model}
	}
	query := component.StatsQuery{By: component.Grouping(opts.by), Session: id.Session, Agent: id.Agent, Model: id.Model, Pipelines: splitList(opts.pipeline, ",")}
	if opts.since != "" {
		period, err := parseSince(opts.since)
		if err != nil {
			return query, err
		}
		query.Since = time.Now().Add(-period)
	}
	return query, nil
}

// printReport prints the overview, or the stats grouped by -by.
func (opts *gainOptions) printReport(ctx context.Context, store *ledger.Ledger, query component.StatsQuery, pricing cost.Context) error {
	painter, err := newPainter(opts.color)
	if err != nil {
		return err
	}
	view, err := opts.view.build(opts.by == "")
	if err != nil {
		return err
	}
	if opts.by == "" {
		return overview(ctx, store, query, opts.asJSON, painter, pricing, view)
	}
	stats, err := store.Stats(ctx, query)
	if err != nil {
		return err
	}
	if opts.asJSON {
		return writeJSON(mcptool.Report(query, stats))
	}
	if opts.asCSV {
		return statsCSV(os.Stdout, mcptool.Report(query, stats))
	}
	painter.renderStats(os.Stdout, query, stats, view)
	return nil
}

// printOneline prints the totals of q on one line, short enough for an
// agent's status line.
func printOneline(ctx context.Context, out io.Writer, store *ledger.Ledger, query component.StatsQuery, pricing cost.Context) error {
	o, err := mcptool.BuildOverview(ctx, store, query)
	if err != nil {
		return err
	}
	costs, err := mcptool.BuildCosts(ctx, store, query, pricing)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("gascoigne: %s tokens saved (%.0f%%)", human(o.Total.Saved), o.Total.SavedPct)
	if costs.InContext > 0 {
		line += fmt.Sprintf(" ~$%.2f", costs.InContext)
	}
	_, err = fmt.Fprintln(out, line)
	return err
}

func printFailures(ctx context.Context, out io.Writer, store *ledger.Ledger, now time.Time) error {
	fs, err := store.FailureList(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "key\tcount\tlast\treason\traw tokens\t")
	for _, f := range fs {
		fmt.Fprintf(out, "%s\t%d\t%s\t%s\t%d\t\n", f.Key, f.Count, ago(f.Last, now), f.Reason, f.RawTokens)
	}
	return nil
}

func failuresJSON(ctx context.Context, store *ledger.Ledger) error {
	fs, err := store.FailureList(ctx)
	if err != nil {
		return err
	}
	type failure struct {
		Key    string                  `json:"key"`
		Count  int                     `json:"count"`
		Last   time.Time               `json:"last"`
		Reason component.FailureReason `json:"reason"`
		Raw    int                     `json:"raw_tokens"`
	}
	out := []failure{}
	for _, f := range fs {
		out = append(out, failure{f.Key, f.Count, f.Last, f.Reason, f.RawTokens})
	}
	return writeJSON(map[string]any{"failures": out})
}

func writeJSON(value any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func overview(ctx context.Context, store *ledger.Ledger, query component.StatsQuery, asJSON bool, paint painter, costs cost.Context, view gainView) error {
	o, err := mcptool.BuildOverview(ctx, store, query)
	if err != nil {
		return err
	}
	if costs != cost.AgentContext {
		if o.Cost, err = mcptool.BuildCosts(ctx, store, query, costs); err != nil {
			return err
		}
	}
	failing, err := store.FailureList(ctx)
	if err != nil {
		return err
	}
	usage, err := store.UsageStats(ctx, query)
	if err != nil {
		return err
	}
	days, err := store.UsageDays(ctx, query)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(struct {
			mcptool.Overview
			FailingSources int                `json:"failing_sources"`
			APIUsage       []ledger.UsageStat `json:"api_usage"`
			APIDays        []ledger.UsageDay  `json:"api_days"`
		}{o, len(failing), usage, days})
	}
	paint.renderOverview(os.Stdout, o, len(failing), usage, days, view)
	return nil
}

// parseSince reads "7d", "4w", "6mo" (30-day months) or a Go duration ("24h", "90m").
func parseSince(text string) (time.Duration, error) {
	day := 24 * time.Hour
	for _, u := range []struct {
		suffix string
		d      time.Duration
	}{{"mo", 30 * day}, {"d", day}, {"w", 7 * day}} {
		if n, err := strconv.Atoi(strings.TrimSuffix(text, u.suffix)); strings.HasSuffix(text, u.suffix) && err == nil && n > 0 {
			return time.Duration(n) * u.d, nil
		}
	}
	d, err := time.ParseDuration(text)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("-since: want 7d, 4w, 6mo or a duration like 24h, got %q", text)
	}
	return d, nil
}

// cmdReset clears savings stats. Filters come from flags only, never from
// GASCOIGNE_* env: deleting should say exactly what it deletes.
// cmdFlush deletes stored originals: the cache behind "gascoigne raw <id>".
func cmdFlush(ctx context.Context, args []string) error {
	var older string
	return withLedger(ctx, "flush", args, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&older, "older", "", "only originals saved before this `period`: 24h, 7d, 4w, 6mo")
	}, func(store *ledger.Ledger, _ *common, _ []string) error {
		var cutoff time.Time
		if older != "" {
			d, err := parseSince(older)
			if err != nil {
				return err
			}
			cutoff = time.Now().Add(-d)
		}
		before, err := store.RawUsage(ctx)
		if err != nil {
			return err
		}
		n, err := store.FlushRaw(ctx, cutoff)
		if err != nil {
			return err
		}
		after, err := store.RawUsage(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("gascoigne: deleted %d stored originals (%s), %d left (%s)\n",
			n, humanBytes(before.Bytes-after.Bytes), after.Count, humanBytes(after.Bytes))
		return nil
	})
}

func humanBytes(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f kB", float64(size)/(1<<10))
	}
	return fmt.Sprintf("%d B", size)
}

func cmdReset(ctx context.Context, args []string) error {
	var (
		all   bool
		since string
	)
	return withLedger(ctx, "reset", args, 0, func(fs *flag.FlagSet) {
		fs.BoolVar(&all, "all", false, "also delete stored originals and failure history (no filters)")
		fs.StringVar(&since, "since", "", "only runs of the last `period`: 24h, 7d, 4w, 6mo")
	}, func(store *ledger.Ledger, shared *common, _ []string) error {
		q := component.StatsQuery{Session: shared.session, Agent: shared.agent, Model: shared.model}
		if since != "" {
			d, err := parseSince(since)
			if err != nil {
				return err
			}
			q.Since = time.Now().Add(-d)
		}
		n, err := store.Reset(ctx, q, all)
		if err != nil {
			return err
		}
		fmt.Printf("gascoigne: deleted %d runs from %s", n, store.Path())
		if all {
			fmt.Print(", all stored originals and failure history")
		}
		fmt.Println()
		return nil
	})
}

// ago says how long before now t was, in the largest whole unit; a week or
// more back it is the date.
func ago(then, now time.Time) string {
	d := now.Sub(then)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return then.Format(time.DateOnly)
}

func failuresCSV(ctx context.Context, out io.Writer, store *ledger.Ledger) error {
	fs, err := store.FailureList(ctx)
	if err != nil {
		return err
	}
	rows := [][]string{{"key", "count", "last", "reason", "raw_tokens"}}
	for _, f := range fs {
		rows = append(rows, []string{f.Key, fmt.Sprint(f.Count), f.Last.Format(time.RFC3339), string(f.Reason), fmt.Sprint(f.RawTokens)})
	}
	return csv.NewWriter(out).WriteAll(rows)
}

// statsCSV prints a grouping, the total last; the columns are the JSON
// report's, tokens as plain numbers.
func statsCSV(out io.Writer, report mcptool.StatsReport) error {
	rows := [][]string{{report.By, "runs", "optimized", "failed", "in_tokens", "out_tokens", "saved_tokens", "saved_pct"}}
	for _, g := range append(report.Groups, report.Total) {
		rows = append(rows, []string{g.Group, fmt.Sprint(g.Runs), fmt.Sprint(g.Optimized), fmt.Sprint(g.Failed),
			fmt.Sprint(g.RawTokens), fmt.Sprint(g.OutTokens), fmt.Sprint(g.Saved), fmt.Sprint(g.SavedPct)})
	}
	return csv.NewWriter(out).WriteAll(rows)
}

// printRefetch lists, per optimizer family, its optimized runs and how many
// of them the agent then fetched raw, highest share first: the rate the
// history filter compares with family_rerequest_rate.
func printRefetch(ctx context.Context, out io.Writer, store *ledger.Ledger, query component.StatsQuery) error {
	query.By = component.ByFamilyOutcome
	stats, err := store.Stats(ctx, query)
	if err != nil {
		return err
	}
	type row struct {
		family    string
		runs, raw int
	}
	byFamily := map[string]*row{}
	for _, s := range stats {
		r := byFamily[s.Family]
		if r == nil {
			r = &row{family: s.Family}
			byFamily[s.Family] = r
		}
		switch s.Outcome {
		case component.Optimized:
			r.runs += s.Runs
		case component.Rerequested:
			r.runs += s.Runs
			r.raw += s.Runs
		}
	}
	if len(byFamily) == 0 {
		_, err := fmt.Fprintln(out, "no optimized runs in the period")
		return err
	}
	rows := slices.SortedFunc(maps.Values(byFamily), func(first, second *row) int {
		return cmp.Or(cmp.Compare(second.raw*first.runs, first.raw*second.runs), cmp.Compare(second.runs, first.runs), cmp.Compare(first.family, second.family))
	})
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "family\truns\tfetched raw\trate\t")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%d\t%d\t%.0f%%\t\n", r.family, r.runs, r.raw, 100*float64(r.raw)/float64(r.runs))
	}
	return w.Flush()
}
