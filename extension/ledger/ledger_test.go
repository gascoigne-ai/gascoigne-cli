package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
	"gorm.io/gorm"
)

func start(t *testing.T, cfg *Config) *Ledger {
	t.Helper()
	l := New(cfg)
	if err := l.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Shutdown(context.Background()) })
	return l
}

func TestRawRoundTrip(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RawTTL: time.Hour})
	ctx := t.Context()
	p := payload.New(payload.CmdOutput, "line1\n\tline2\x00")
	p.Set("cmd", "ls")

	id, err := l.SaveRaw(ctx, "cmd:ls", p)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := l.SaveRaw(ctx, "cmd:ls", p); again != id {
		t.Fatalf("id not content-derived: %s != %s", again, id)
	}
	key, got, err := l.GetRaw(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if key != "cmd:ls" || got.Text() != p.Text() || got.Attrs["cmd"] != "ls" {
		t.Fatalf("GetRaw = %q %+v", key, got)
	}
	if _, _, err := l.GetRaw(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
}

func TestRawStoredCompressed(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	text := strings.Repeat("ok  \tgithub.com/example/pkg\t0.012s\n", 200)
	id, err := l.SaveRaw(ctx, "", payload.New(payload.CmdOutput, text))
	if err != nil {
		t.Fatal(err)
	}
	u, err := l.RawUsage(ctx)
	if err != nil || u.Count != 1 || u.Bytes == 0 || u.Bytes > int64(len(text))/10 {
		t.Fatalf("usage %+v (text %d bytes), err %v", u, len(text), err)
	}
	if _, got, err := l.GetRaw(ctx, id); err != nil || got.Text() != text {
		t.Fatalf("round trip: err %v", err)
	}
}

func TestRawReadsUncompressedRows(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	// A row as saved before originals were compressed.
	if err := l.db.Create(&raw{ID: "old", Key: "cmd:ls", Payload: []byte(`{"blocks":[{"kind":"cmd_output","text":"a\nb"}]}`)}).Error; err != nil {
		t.Fatal(err)
	}
	if _, got, err := l.GetRaw(t.Context(), "old"); err != nil || got.Text() != "a\nb" {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestFlushRaw(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	old, _ := l.SaveRaw(ctx, "", payload.New(payload.Message, "old"))
	l.db.Model(&raw{}).Where("id = ?", old).Update("created", time.Now().Add(-48*time.Hour).UnixMilli())
	fresh, _ := l.SaveRaw(ctx, "", payload.New(payload.Message, "fresh"))

	if n, err := l.FlushRaw(ctx, time.Now().Add(-24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("flush older: n %d, err %v", n, err)
	}
	if _, _, err := l.GetRaw(ctx, old); !errors.Is(err, ErrNotFound) {
		t.Error("old original kept")
	}
	if _, _, err := l.GetRaw(ctx, fresh); err != nil {
		t.Error("fresh original flushed")
	}
	if n, err := l.FlushRaw(ctx, time.Time{}); err != nil || n != 1 {
		t.Fatalf("flush all: n %d, err %v", n, err)
	}
	if u, _ := l.RawUsage(ctx); u.Count != 0 {
		t.Errorf("left %+v", u)
	}
}

func TestReopenAndPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.db")
	l := start(t, &Config{Path: path})
	id, err := l.SaveRaw(t.Context(), "", payload.New(payload.Message, "x"))
	if err != nil {
		t.Fatal(err)
	}
	l.Shutdown(t.Context())

	time.Sleep(5 * time.Millisecond)
	l = start(t, &Config{Path: path, RawTTL: time.Millisecond})
	if _, _, err := l.GetRaw(t.Context(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("raw not pruned: %v", err)
	}
}

func TestFailures(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	for range 2 {
		if err := l.MarkFailure(ctx, "cmd:ls", component.ReasonError); err != nil {
			t.Fatal(err)
		}
	}
	if f, _ := l.Failures(ctx, "cmd:ls"); f.Count != 2 || f.Reason != component.ReasonError || f.Last.IsZero() {
		t.Fatalf("Failures = %+v, want 2× error", f)
	}
	fs, err := l.FailureList(ctx)
	if err != nil || len(fs) != 1 || fs[0].Reason != component.ReasonError {
		t.Fatalf("FailureList = %+v, %v", fs, err)
	}
	if err := l.Forget(ctx, "cmd:ls"); err != nil {
		t.Fatal(err)
	}
	if f, _ := l.Failures(ctx, "cmd:ls"); f.Count != 0 {
		t.Fatalf("Failures after Forget = %+v", f)
	}
}

// gain -failures must show what a failing key cost: raw tokens of runs the
// history filter bypassed since the failure, not other bypasses or older runs.
func TestFailureListCountsRawTokensSinceFailure(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	run := func(key, filter string, tokens int) {
		t.Helper()
		ev := component.Event{TS: time.Now().Add(time.Second), Key: key, RawTokens: tokens, OutTokens: tokens, Outcome: component.Bypassed, Filter: filter}
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.MarkFailure(ctx, "cmd:ls", component.ReasonError); err != nil {
		t.Fatal(err)
	}
	run("cmd:ls", "history", 300)
	run("cmd:ls", "history", 200)
	run("cmd:ls", "minsize", 50)
	run("cmd:other", "history", 900)
	fs, err := l.FailureList(ctx)
	if err != nil || len(fs) != 1 || fs[0].RawTokens != 500 {
		t.Fatalf("FailureList = %+v, %v; want 500 raw tokens", fs, err)
	}
}

func TestStats(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	events := []component.Event{
		{Session: "s1", Command: "npm install", Route: "default", RawTokens: 100, OutTokens: 20, Outcome: component.Optimized, Steps: []component.Step{
			{Optimizer: "npm", Family: "js", Dialect: "pkg/npm", RawTokens: 100, OutTokens: 50},
			{Optimizer: "log", Family: "data", Dialect: "log/app", RawTokens: 50, OutTokens: 20},
		}},
		{Session: "s1", Command: "npm install", Route: "default", RawTokens: 50, OutTokens: 50, Outcome: component.Failed, Filter: "npm", Reason: "npm: boom"},
		{Session: "s2", Command: "ls", RawTokens: 10, OutTokens: 10, Outcome: component.Bypassed, Filter: "minsize", Reason: "10 tokens < min_tokens 200"},
		{Session: "s2", Command: "bun test", Route: "default", RawTokens: 40, OutTokens: 10, Outcome: component.Optimized, Steps: []component.Step{
			{Optimizer: "bun", Family: "js", Dialect: "pkg/bun", RawTokens: 40, OutTokens: 10},
		}},
	}
	now := time.Now()
	for i, ev := range events {
		ev.TS = now.Add(time.Duration(i) * time.Second) // distinct, so session order (latest first) is deterministic
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		q    component.StatsQuery
		want []component.Stat
	}{
		{component.StatsQuery{}, []component.Stat{
			{Group: "default", Runs: 3, Optimized: 2, Failed: 1, RawTokens: 190, OutTokens: 80},
			{Group: "-", Runs: 1, RawTokens: 10, OutTokens: 10},
		}},
		{component.StatsQuery{By: component.BySession}, []component.Stat{
			{Group: "s2", Runs: 2, Optimized: 1, RawTokens: 50, OutTokens: 20},
			{Group: "s1", Runs: 2, Optimized: 1, Failed: 1, RawTokens: 150, OutTokens: 70},
		}},
		{component.StatsQuery{By: component.ByCommand}, []component.Stat{
			{Group: "npm install", Runs: 2, Optimized: 1, Failed: 1, RawTokens: 150, OutTokens: 70},
			{Group: "bun test", Runs: 1, Optimized: 1, RawTokens: 40, OutTokens: 10},
			{Group: "ls", Runs: 1, RawTokens: 10, OutTokens: 10},
		}},
		{component.StatsQuery{By: component.ByOutcome}, []component.Stat{
			{Group: "optimized", Runs: 2, Optimized: 2, RawTokens: 140, OutTokens: 30},
			{Group: "bypassed", Runs: 1, RawTokens: 10, OutTokens: 10},
			{Group: "error", Runs: 1, Failed: 1, RawTokens: 50, OutTokens: 50},
		}},
		{component.StatsQuery{By: component.ByReason}, []component.Stat{
			{Group: "npm", Command: "npm install", Outcome: "error", Reason: "npm: boom", Runs: 1, Failed: 1, RawTokens: 50, OutTokens: 50},
			{Group: "minsize", Command: "ls", Outcome: "bypassed", Reason: "10 tokens < min_tokens 200", Runs: 1, RawTokens: 10, OutTokens: 10},
		}},
		{component.StatsQuery{By: component.ByFamily}, []component.Stat{
			{Group: "js", Family: "js", Runs: 2, Optimized: 2, RawTokens: 140, OutTokens: 60},
			{Group: "data", Family: "data", Runs: 1, Optimized: 1, RawTokens: 50, OutTokens: 20},
		}},
		{component.StatsQuery{By: component.ByDialect}, []component.Stat{
			{Group: "pkg/npm", Family: "js", Runs: 1, Optimized: 1, RawTokens: 100, OutTokens: 50},
			{Group: "log/app", Family: "data", Runs: 1, Optimized: 1, RawTokens: 50, OutTokens: 20}, // ties sort by name
			{Group: "pkg/bun", Family: "js", Runs: 1, Optimized: 1, RawTokens: 40, OutTokens: 10},
		}},
		{component.StatsQuery{By: component.ByOptimizer, Session: "s1"}, []component.Stat{
			{Group: "npm", Family: "js", Runs: 1, Optimized: 1, RawTokens: 100, OutTokens: 50},
			{Group: "log", Family: "data", Runs: 1, Optimized: 1, RawTokens: 50, OutTokens: 20},
		}},
	}
	for _, tt := range tests {
		got, err := l.Stats(ctx, tt.q)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			if got[i].First.IsZero() || got[i].Last.Before(got[i].First) {
				t.Errorf("%+v: bad time range %v..%v", tt.q, got[i].First, got[i].Last)
			}
			got[i].First, got[i].Last = time.Time{}, time.Time{}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%+v:\n got  %+v\n want %+v", tt.q, got, tt.want)
		}
	}
	if _, err := l.Stats(ctx, component.StatsQuery{By: "bogus"}); err == nil {
		t.Error("unknown grouping accepted")
	}
}

func TestEnvPathOverrides(t *testing.T) {
	want := filepath.Join(t.TempDir(), "env.db")
	t.Setenv(EnvPath, want)
	got, err := (&Config{Path: "/nope.db"}).File()
	if err != nil || got != want {
		t.Fatalf("path = %q, %v", got, err)
	}
}

func TestStatsDimensionsAndFilters(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	now := time.Now()
	day := 24 * time.Hour
	for _, ev := range []component.Event{
		{TS: now, Agent: "claude-code", Model: "opus", RawTokens: 100, OutTokens: 10, Outcome: component.Optimized},
		{TS: now.Add(-2 * day), Agent: "claude-code", Model: "opus", RawTokens: 50, OutTokens: 25, Outcome: component.Optimized},
		{TS: now.Add(-40 * day), Agent: "codex", Model: "gpt", RawTokens: 80, OutTokens: 20, Outcome: component.Optimized},
	} {
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	groups := func(query component.StatsQuery) []string {
		t.Helper()
		stats, err := l.Stats(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range stats {
			out = append(out, fmt.Sprintf("%s:%d", s.Group, s.Saved()))
		}
		return out
	}
	dayKey := func(moment time.Time) string { return moment.Format(time.DateOnly) }
	tests := []struct {
		name string
		q    component.StatsQuery
		want []string
	}{
		{"agent", component.StatsQuery{By: component.ByAgent}, []string{"claude-code:115", "codex:60"}},
		{"model filtered", component.StatsQuery{By: component.ByModel, Agent: "codex"}, []string{"gpt:60"}},
		{"since", component.StatsQuery{By: component.ByAgent, Since: now.Add(-7 * day)}, []string{"claude-code:115"}},
		{"day is chronological", component.StatsQuery{By: component.ByDay}, []string{
			dayKey(now.Add(-40*day)) + ":60", dayKey(now.Add(-2*day)) + ":25", dayKey(now) + ":90"}},
		{"month", component.StatsQuery{By: component.ByMonth, Since: now.Add(-time.Hour)}, []string{now.Format("2006-01") + ":90"}},
	}
	for _, tt := range tests {
		if got := groups(tt.q); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRecent(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	now := time.Now()
	for i, s := range []string{"a", "b", "a"} {
		ev := component.Event{TS: now.Add(time.Duration(i) * time.Second), Session: s, Command: fmt.Sprint("cmd", i),
			Outcome: component.Optimized, RawTokens: 100, OutTokens: 10, RawID: fmt.Sprint("raw", i),
			Steps: []component.Step{{Optimizer: "git", Family: "vcs", Dialect: "vcs/git-log", RawTokens: 100, OutTokens: 10}}}
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Recent(ctx, component.StatsQuery{}, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Command != "cmd2" || got[1].Command != "cmd1" {
		t.Fatalf("want the 2 newest, newest first: %+v", got)
	}
	if got[0].RawID != "raw2" || len(got[0].Steps) != 1 || got[0].Steps[0].Dialect != "vcs/git-log" {
		t.Fatalf("fields or steps missing: %+v", got[0])
	}
	newer, err := l.Recent(ctx, component.StatsQuery{Session: "a"}, got[1].ID-1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(newer) != 1 || newer[0].Command != "cmd2" {
		t.Fatalf("after id and session filter: %+v", newer)
	}
}

func TestReset(t *testing.T) {
	ctx := t.Context()
	setup := func(t *testing.T) *Ledger {
		l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RawTTL: time.Hour})
		for _, s := range []string{"a", "b", "b"} {
			ev := component.Event{TS: time.Now(), Session: s, Outcome: component.Optimized, RawTokens: 10, OutTokens: 1,
				Steps: []component.Step{{Optimizer: "git", Family: "vcs", RawTokens: 10, OutTokens: 1}}}
			if err := l.Record(ctx, ev); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := l.SaveRaw(ctx, "cmd:ls", payload.New(payload.CmdOutput, "x")); err != nil {
			t.Fatal(err)
		}
		if err := l.MarkFailure(ctx, "cmd:ls", "manual"); err != nil {
			t.Fatal(err)
		}
		return l
	}
	t.Run("one session keeps the rest", func(t *testing.T) {
		l := setup(t)
		n, err := l.Reset(ctx, component.StatsQuery{Session: "b"}, false)
		if err != nil || n != 2 {
			t.Fatalf("deleted %d, %v", n, err)
		}
		left, _ := l.Recent(ctx, component.StatsQuery{}, 0, 10)
		if len(left) != 1 || left[0].Session != "a" || len(left[0].Steps) != 1 {
			t.Fatalf("left: %+v", left)
		}
		if f, _ := l.Failures(ctx, "cmd:ls"); f.Count != 1 {
			t.Fatal("failure history must survive a stats reset")
		}
	})
	t.Run("everything", func(t *testing.T) {
		l := setup(t)
		n, err := l.Reset(ctx, component.StatsQuery{}, true)
		if err != nil || n != 3 {
			t.Fatalf("deleted %d, %v", n, err)
		}
		var steps int64
		l.db.Model(&step{}).Count(&steps)
		if steps != 0 {
			t.Fatalf("%d orphan steps", steps)
		}
		if f, _ := l.Failures(ctx, "cmd:ls"); f.Count != 0 {
			t.Fatal("failures kept")
		}
		var raws int64
		l.db.Model(&raw{}).Count(&raws)
		if raws != 0 {
			t.Fatal("originals kept")
		}
	})
	t.Run("everything refuses filters", func(t *testing.T) {
		l := setup(t)
		if _, err := l.Reset(ctx, component.StatsQuery{Session: "a"}, true); err == nil {
			t.Fatal("originals and failures have no session: a filtered full reset would be a lie")
		}
	})
}

func TestPath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l.db")
	if got := start(t, &Config{Path: p}).Path(); got != p {
		t.Fatalf("Path() = %q", got)
	}
}

func TestOutputKeptWithOriginal(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	id, err := l.SaveRaw(ctx, "cmd:x", payload.New(payload.CmdOutput, "long original\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := l.GetOutput(ctx, id); ok {
		t.Fatal("output before any run")
	}
	if err := l.Record(ctx, component.Event{TS: time.Now(), RawID: id, Outcome: component.Optimized, Output: "short\n"}); err != nil {
		t.Fatal(err)
	}
	if out, ok, err := l.GetOutput(ctx, id); err != nil || !ok || out != "short\n" {
		t.Fatalf("got %q %v %v", out, ok, err)
	}
	if _, ok, err := l.GetOutput(ctx, "unknown"); ok || err != nil {
		t.Fatalf("unknown id: %v %v", ok, err)
	}
}

func TestPage(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	for i, o := range []component.Outcome{component.Optimized, component.Bypassed, component.Optimized, component.Unchanged} {
		if err := l.Record(ctx, component.Event{TS: time.Now(), Key: fmt.Sprint(i), Outcome: o}); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := l.Page(ctx, component.StatsQuery{}, Page{Limit: 10})
	opt, _ := l.Page(ctx, component.StatsQuery{}, Page{Outcomes: []string{"optimized"}, Limit: 10})
	older, _ := l.Page(ctx, component.StatsQuery{}, Page{Before: all[1].ID, Limit: 10})
	if len(all) != 4 || len(opt) != 2 || len(older) != 2 || older[0].ID != all[2].ID {
		t.Fatalf("all %d, optimized %d, older %v", len(all), len(opt), older)
	}
}

const rawReq = "raw requested: attr raw=true (-raw, MCP raw)"

func recordRuns(t *testing.T, ledger *Ledger, runs ...component.Event) {
	t.Helper()
	ts := time.Now().Add(-time.Minute)
	for _, e := range runs {
		ts = ts.Add(time.Millisecond)
		e.TS, e.Session = ts, "s"
		if err := ledger.Record(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
}

func pageKeys(t *testing.T, ledger *Ledger, page Page) []string {
	t.Helper()
	page.Limit = 10
	got, err := ledger.Page(t.Context(), component.StatsQuery{}, page)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range got {
		out = append(out, e.Key+":"+string(e.Outcome))
	}
	return out
}

func TestRerequestedOutcome(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	opt, byp := component.Optimized, component.Bypassed
	recordRuns(t, l,
		component.Event{Key: "direct", Outcome: byp, Reason: rawReq}, // asked raw at once
		component.Event{Key: "rerun", Outcome: opt},
		component.Event{Key: "rerun", Outcome: byp, Reason: rawReq}, // reran raw after an optimized run
		component.Event{Key: "fetched", Outcome: opt},
		component.Event{Key: "fetched", Outcome: opt},
		component.Event{Key: "other", Outcome: byp, Reason: "45 tokens < min_tokens 200"},
	)
	// The agent fetched the original of the latest "fetched" run.
	if err := l.MarkFailure(t.Context(), "fetched", component.ReasonRawRequested); err != nil {
		t.Fatal(err)
	}
	if got, want := pageKeys(t, l, Page{Outcomes: []string{"rerequested"}}), []string{"fetched:rerequested", "rerun:rerequested"}; !slices.Equal(got, want) {
		t.Errorf("rerequested: %v, want %v", got, want)
	}
	if got, want := pageKeys(t, l, Page{RawAsked: true}), []string{"direct:bypassed"}; !slices.Equal(got, want) {
		t.Errorf("raw: %v, want %v", got, want)
	}
	if got := pageKeys(t, l, Page{Outcomes: []string{"optimized"}}); !slices.Equal(got, []string{"fetched:optimized"}) {
		t.Errorf("optimized: %v", got)
	}
}

func TestImpact(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	recordRuns(t, l,
		component.Event{Key: "a", Outcome: component.Optimized, RawTokens: 1000, OutTokens: 100},
		component.Event{Key: "b", Outcome: component.Optimized, RawTokens: 500, OutTokens: 50},
		component.Event{Key: "c", Outcome: component.Unchanged, RawTokens: 300, OutTokens: 300},
	)
	// The agent asked for the original of "b": it read 50 + 500 where 500 would do.
	if err := l.MarkFailure(ctx, "b", component.ReasonRawRequested); err != nil {
		t.Fatal(err)
	}
	days, err := l.Impact(ctx, component.StatsQuery{})
	if err != nil || len(days) != 1 {
		t.Fatalf("days %v, %v", days, err)
	}
	if d := days[0]; d.Optimized != 1 || d.Saved != 900 || d.Rerequested != 1 || d.Wasted != 50 {
		t.Errorf("impact %+v", d)
	}
	stats, err := l.Stats(ctx, component.StatsQuery{By: component.ByOutcome})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stats {
		if s.Group == "rerequested" && (s.RawTokens != 500 || s.OutTokens != 550) {
			t.Errorf("rerequested raw %d out %d, want 500 and 550 (read twice)", s.RawTokens, s.OutTokens)
		}
	}
}

func TestMigrateRerequested(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	opt, byp := component.Optimized, component.Bypassed
	recordRuns(t, l,
		component.Event{Key: "rerun", Outcome: opt},
		component.Event{Key: "rerun", Outcome: byp, Reason: rawReq},
		component.Event{Key: "fetched", Outcome: opt},
		component.Event{Key: "fetched", Outcome: opt},
		component.Event{Key: "plain", Outcome: opt},
	)
	// State of a database from before the outcome existed.
	if err := l.db.Exec("UPDATE events SET outcome = 'optimized' WHERE outcome = 'rerequested'").Error; err != nil {
		t.Fatal(err)
	}
	if err := l.db.Create(&failure{Key: "fetched", Count: 1, LastTS: time.Now().UnixMilli(), Reason: string(component.ReasonRawRequested)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := l.db.Exec("PRAGMA user_version = 1").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second run must change nothing
		if err := l.migrateRerequested(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"plain:optimized", "fetched:rerequested", "fetched:optimized", "rerun:bypassed", "rerun:rerequested"}
	if got := pageKeys(t, l, Page{}); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// An old database has no events.type column: starting adds it, old rows read
// as unknown, new rows keep their type, and a second start changes nothing.
func TestMigrateAddsTypeColumn(t *testing.T) {
	cfg := &Config{Path: filepath.Join(t.TempDir(), "l.db")}
	ctx := t.Context()
	l := New(cfg)
	if err := l.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.db.Exec(`ALTER TABLE events DROP COLUMN "type"`).Error; err != nil {
		t.Fatal(err)
	}
	if err := l.db.Exec("INSERT INTO events (ts, session, agent, model, command, pipeline, key, route, optimizers, raw_tokens, out_tokens, duration_ms, raw_id, outcome, filter, reason) VALUES (strftime('%s', 'now') * 1000, '', '', '', '', 'exec', 'old', 'r', '', 10, 10, 0, '', 'unchanged', '', '')").Error; err != nil {
		t.Fatal(err)
	}
	if err := l.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second start must change nothing
		l = New(cfg)
		if err := l.Start(ctx, nil); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Shutdown(context.Background()) })
		if err := l.Record(ctx, component.Event{TS: time.Now(), Pipeline: "exec", Key: "new", Outcome: component.Unchanged, Type: "fs/code"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Page(ctx, component.StatsQuery{}, Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, entry := range got {
		types[entry.Key] = entry.Type
	}
	if len(got) != 3 || types["old"] != "" || types["new"] != "fs/code" {
		t.Errorf("types after migration = %v over %d rows", types, len(got))
	}
}

func TestRecentOutputs(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	now := time.Now()
	run := func(session, key, original, output string, ago time.Duration) {
		t.Helper()
		id, err := l.SaveRaw(ctx, key, payload.New(payload.CmdOutput, original))
		if err != nil {
			t.Fatal(err)
		}
		ev := component.Event{TS: now.Add(-ago), Session: session, Key: key, RawID: id, Outcome: component.Optimized, Output: output}
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	run("s1", "cmd:go test", "old original\n", "old\n", time.Hour)
	run("s1", "cmd:go test", "first original\n", "first\n", 3*time.Minute)
	run("s1", "cmd:go test", "second original\n", "second\n", time.Minute)
	run("s2", "cmd:go test", "other session\n", "other\n", time.Minute)
	run("s1", "cmd:go vet", "other key\n", "vet\n", time.Minute)

	got, err := l.RecentOutputs(ctx, "s1", "cmd:go test", now.Add(-10*time.Minute), 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"second\n", "first\n"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, _ := l.RecentOutputs(ctx, "s1", "cmd:go test", now.Add(-10*time.Minute), 1); len(got) != 1 {
		t.Fatalf("limit 1: got %q", got)
	}
}

// A rerun folds against the full output an earlier run showed. The same original
// hashes to one raw row, so a later run's folded text used to overwrite that
// output and the run after it was compared with a pointer instead of the lines.
func TestRecordKeepsFirstOutputOfRepeatedOriginal(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	now := time.Now()
	id, err := l.SaveRaw(ctx, "cmd:go test", payload.New(payload.CmdOutput, "same original\n"))
	if err != nil {
		t.Fatal(err)
	}
	for i, output := range []string{"full output\n", "[\u2191 folded]\n", "[\u2191 folded again]\n"} {
		ev := component.Event{TS: now.Add(time.Duration(i-3) * time.Minute), Session: "s1", Key: "cmd:go test", RawID: id, Outcome: component.Optimized, Output: output}
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := l.GetOutput(ctx, id)
	if err != nil || !ok || got != "full output\n" {
		t.Fatalf("stored output = %q (%v, %v), want the first full output", got, ok, err)
	}
}

func TestRawIDShortAndUnique(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	p := payload.New(payload.CmdOutput, "original\n")
	id, err := l.SaveRaw(ctx, "cmd:x", p)
	if err != nil || len(id) != 8 {
		t.Fatalf("id %q (%v), want 8 hex", id, err)
	}
	if again, _ := l.SaveRaw(ctx, "cmd:x", p); again != id {
		t.Fatalf("same original: id %q, want %q", again, id)
	}

	// Another original already holding the next one's 8-hex prefix.
	q := payload.New(payload.CmdOutput, "other\n")
	sum := sha256.Sum256([]byte(q.Text()))
	prefix := hex.EncodeToString(sum[:])[:8]
	other, _ := pack([]byte(`{"blocks":[]}`))
	if err := l.db.Create(&raw{ID: prefix, Key: "cmd:y", Payload: other}).Error; err != nil {
		t.Fatal(err)
	}
	id2, err := l.SaveRaw(ctx, "cmd:z", q)
	if err != nil || id2 != hex.EncodeToString(sum[:])[:12] {
		t.Fatalf("collision: id %q (%v), want the 12-hex prefix", id2, err)
	}
	if _, got, err := l.GetRaw(ctx, id2); err != nil || got.Text() != "other\n" {
		t.Fatalf("GetRaw(%s) = %v, %v", id2, got, err)
	}
}

func TestRawSameTextStoredOnce(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	a := payload.New(payload.CmdOutput, "same output\n")
	a.Set(payload.AttrSession, "s1")
	b := payload.New(payload.CmdOutput, "same output\n")
	b.Set(payload.AttrSession, "s2")
	ida, _ := l.SaveRaw(ctx, "cmd:x", a)
	idb, _ := l.SaveRaw(ctx, "cmd:x", b)
	var n int64
	l.db.Model(&raw{}).Count(&n)
	if ida != idb || n != 1 {
		t.Fatalf("ids %s %s, %d rows; want one", ida, idb, n)
	}
}

func TestLongKeys(t *testing.T) {
	long := "cmd:" + strings.Repeat("echo heredoc line; ", 40)
	if k := storedKey(long); len(k) > maxKey || !strings.HasPrefix(k, long[:keyPrefix]) || k == storedKey(long+"x") {
		t.Fatalf("storedKey: %q", k)
	}
	if storedKey("cmd:go test") != "cmd:go test" {
		t.Fatal("short key changed")
	}
	if k := storedKey("cmd:" + strings.Repeat("ż", 120)); !utf8.ValidString(k) {
		t.Fatalf("cut inside a rune: %q", k)
	}

	path := filepath.Join(t.TempDir(), "l.db")
	l := start(t, &Config{Path: path})
	ctx := t.Context()
	// A ledger written before keys were shortened.
	l.db.Exec("PRAGMA user_version = 0")
	l.db.Create(&event{TS: 1, Pipeline: "cli", Key: long, Route: "r", Optimizers: "", Outcome: "optimized"})
	l.db.Create(&failure{Key: long, Count: 2})
	if err := l.migrateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	var keys []string
	l.db.Model(&event{}).Pluck("key", &keys)
	if len(keys) != 1 || keys[0] != storedKey(long) {
		t.Fatalf("event keys %q", keys)
	}
	if f, err := l.Failures(ctx, long); err != nil || f.Count != 2 {
		t.Fatalf("failures by full key: %+v %v", f, err)
	}
	if err := l.MarkFailure(ctx, long, "x"); err != nil {
		t.Fatal(err)
	}
	if f, _ := l.Failures(ctx, long); f.Count != 3 {
		t.Fatalf("count %d after mark", f.Count)
	}
}

func TestLedgerFilePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "l.db")
	start(t, &Config{Path: path})
	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: mode %v, %v; want %v", p, fi.Mode().Perm(), err, want)
		}
	}
}

func TestPruneUsesLedgerClock(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RawTTL: time.Hour})
	id, err := l.SaveRaw(t.Context(), "", payload.New(payload.Message, "x"))
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if err := l.prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.GetRaw(t.Context(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("raw older than raw_ttl by the ledger clock not pruned: %v", err)
	}
}

// A source that was fetched raw once kept its failure until the TTL, so it
// stayed on the gentle route long after the agent was happy with its results.
// Recover_after optimized runs in a row without a new failure forgive one.
func TestOptimizedRunsForgiveFailures(t *testing.T) {
	ctx := t.Context()
	run := func(ledger *Ledger, key string, outcome component.Outcome) {
		t.Helper()
		if err := ledger.Record(ctx, component.Event{TS: time.Now(), Key: key, Command: "go test", Outcome: outcome, RawTokens: 100, OutTokens: 10}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(ledger *Ledger, key string) int {
		t.Helper()
		info, err := ledger.Failures(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return info.Count
	}
	fail := func(ledger *Ledger, key string) {
		t.Helper()
		if err := ledger.MarkFailure(ctx, key, component.ReasonRawRequested); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("forgives one failure per run of successes", func(t *testing.T) {
		l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RecoverAfter: 3})
		fail(l, "cmd:a")
		fail(l, "cmd:a")
		for range 2 {
			run(l, "cmd:a", component.Optimized)
		}
		if got := count(l, "cmd:a"); got != 2 {
			t.Fatalf("after 2 successes count = %d, want 2", got)
		}
		run(l, "cmd:a", component.Optimized)
		if got := count(l, "cmd:a"); got != 1 {
			t.Fatalf("after 3 successes count = %d, want 1", got)
		}
		for range 3 {
			run(l, "cmd:a", component.Optimized)
		}
		if got := count(l, "cmd:a"); got != 0 {
			t.Fatalf("after 6 successes count = %d, want 0", got)
		}
	})
	t.Run("a new failure restarts the run", func(t *testing.T) {
		l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RecoverAfter: 3})
		fail(l, "cmd:b")
		run(l, "cmd:b", component.Optimized)
		run(l, "cmd:b", component.Optimized)
		fail(l, "cmd:b") // the agent asked for the original: those two did not count
		run(l, "cmd:b", component.Optimized)
		run(l, "cmd:b", component.Optimized)
		if got := count(l, "cmd:b"); got != 2 {
			t.Fatalf("count = %d, want 2", got)
		}
	})
	t.Run("runs that were not optimized do not count", func(t *testing.T) {
		l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db"), RecoverAfter: 2})
		fail(l, "cmd:c")
		run(l, "cmd:c", component.Unchanged)
		run(l, "cmd:c", component.Bypassed)
		if got := count(l, "cmd:c"); got != 1 {
			t.Fatalf("count = %d, want 1", got)
		}
	})
	t.Run("off", func(t *testing.T) {
		l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
		fail(l, "cmd:d")
		for range 10 {
			run(l, "cmd:d", component.Optimized)
		}
		if got := count(l, "cmd:d"); got != 1 {
			t.Fatalf("count = %d, want 1", got)
		}
	})
}

// A failed insert followed by a failed lookup must surface the lookup error,
// not read as "id taken by other text" and move on to a longer id.
func TestSaveRawReturnsHoldsError(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	boom := errors.New("boom")
	failQuery := false
	if err := l.db.Callback().Create().Before("gorm:create").Register("test:fail_create", func(tx *gorm.DB) {
		failQuery = true
		tx.AddError(errors.New("insert failed"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := l.db.Callback().Query().Before("gorm:query").Register("test:fail_query", func(tx *gorm.DB) {
		if failQuery {
			failQuery = false // one lookup only: a retry with a longer id would succeed
			tx.AddError(boom)
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err := l.SaveRaw(t.Context(), "", payload.New(payload.Message, "x"))
	if !errors.Is(err, boom) {
		t.Fatalf("err %v, want holds error", err)
	}
}

// Rows from before the columns, and runs that never saw the command finish
// (hooks), must read back as unknown, not as exit 0 after 0 ms.
func TestRecentKeepsExitRuntimeAndCwd(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	exit, run := 2, 1500*time.Millisecond
	events := []component.Event{
		{TS: time.Now(), Command: "go vet", Outcome: component.Bypassed, ExitCode: &exit, Run: &run, Cwd: "work/repo"},
		{TS: time.Now().Add(time.Second), Command: "grep", Outcome: component.Bypassed},
	}
	for _, ev := range events {
		if err := l.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Recent(ctx, component.StatsQuery{}, 0, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("recent: %+v, %v", got, err)
	}
	unknown, known := got[0], got[1] // newest first
	if known.ExitCode == nil || *known.ExitCode != 2 || known.Run == nil || *known.Run != run || known.Cwd != "work/repo" {
		t.Fatalf("recorded fields lost: %+v", known)
	}
	if unknown.ExitCode != nil || unknown.Run != nil || unknown.Cwd != "" {
		t.Fatalf("unknown must stay unknown: %+v", unknown)
	}
}
