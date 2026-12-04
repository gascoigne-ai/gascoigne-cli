package mcptool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gascoigne-ai/gascoigne-cli/component"
)

func TestReport(t *testing.T) {
	ts := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	r := Report(component.StatsQuery{By: component.ByFamily, Session: "s1"}, []component.Stat{
		{Group: "js", Runs: 2, Optimized: 2, RawTokens: 300, OutTokens: 100, First: ts, Last: ts},
		{Group: "data", Runs: 1, Optimized: 1, RawTokens: 100, OutTokens: 99, First: ts, Last: ts},
	})
	got, _ := json.Marshal(r)
	want := `{"by":"family","session":"s1","groups":[` +
		`{"group":"js","runs":2,"optimized":2,"failed":0,"raw_tokens":300,"out_tokens":100,"saved_tokens":200,"saved_pct":66.7,"first":"2026-10-01T12:00:00Z","last":"2026-10-01T12:00:00Z"},` +
		`{"group":"data","runs":1,"optimized":1,"failed":0,"raw_tokens":100,"out_tokens":99,"saved_tokens":1,"saved_pct":1,"first":"2026-10-01T12:00:00Z","last":"2026-10-01T12:00:00Z"}],` +
		`"total":{"group":"total","runs":3,"optimized":3,"failed":0,"raw_tokens":400,"out_tokens":199,"saved_tokens":201,"saved_pct":50.3}}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestReportEmpty(t *testing.T) {
	got, _ := json.Marshal(Report(component.StatsQuery{}, nil))
	if want := `{"by":"route","groups":[],"total":{"group":"total","runs":0,"optimized":0,"failed":0,"raw_tokens":0,"out_tokens":0,"saved_tokens":0,"saved_pct":0}}`; string(got) != want {
		t.Fatalf("got %s", got)
	}
}

type fakeLedger struct{ component.Ledger }

func (fakeLedger) Stats(_ context.Context, query component.StatsQuery) ([]component.Stat, error) {
	switch query.By {
	case component.ByOutcome:
		return []component.Stat{{Group: "optimized", Runs: 1, RawTokens: 100, OutTokens: 10}, {Group: "bypassed", Runs: 2, RawTokens: 30, OutTokens: 30}}, nil
	case component.ByCommand:
		return []component.Stat{{Group: "go test", Runs: 1, Optimized: 1, RawTokens: 100, OutTokens: 10}, {Group: "ls", Runs: 2, RawTokens: 30, OutTokens: 30}}, nil
	case component.ByOptimizer:
		return []component.Stat{{Group: "go", Family: "go", Runs: 1, RawTokens: 100, OutTokens: 10}}, nil
	case component.ByReason:
		return []component.Stat{
			{Group: "minsize", Command: "ls", Outcome: "bypassed", Reason: "15 tokens < min_tokens 200", Runs: 2, RawTokens: 30, OutTokens: 30},
			{Group: "json", Command: "curl", Outcome: "error", Reason: "unexpected EOF", Runs: 1, Failed: 1, RawTokens: 2, OutTokens: 2},
		}, nil
	}
	return nil, nil
}

func TestOverview(t *testing.T) {
	o, err := BuildOverview(t.Context(), fakeLedger{}, component.StatsQuery{Session: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	table := o.Table()
	for _, want := range []string{
		"session s1",
		"3 runs · 1 optimized · 2 skipped · 0 failed · 130 → 40 tokens · saved 90 (69.2%)",
		"by outcome", "bypassed", "by command", "go test", "by optimizer", "go         go",
		"skipped", "minsize", "15 tokens < min_tokens 200", "failed", "unexpected EOF",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("missing %q in:\n%s", want, table)
		}
	}
	data, _ := json.Marshal(o)
	for _, key := range []string{`"outcomes":`, `"commands":`, `"optimizers":`, `"skipped":`, `"failed":`, `"unchanged":[]`, `"reason":"unexpected EOF"`, `"family":"go"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("json missing %s: %s", key, data)
		}
	}
}

func TestFillDays(t *testing.T) {
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)
	got := fillDays([]StatsJSON{{Group: "2026-10-02", Runs: 3}}, from, from.AddDate(0, 0, 2))
	if len(got) != 3 || got[0].Group != "2026-10-01" || got[1].Runs != 3 || got[2].Group != "2026-10-03" {
		t.Fatalf("got %+v", got)
	}
}

// A period that is not a whole number of days (36h at 11:00 starts the day
// before yesterday at 23:00) must still end with today: its data is in the
// groups and must not be dropped by the fill.
func TestFillDaysEndsWithToday(t *testing.T) {
	now := time.Date(2026, 10, 29, 11, 0, 0, 0, time.Local)
	for _, span := range []time.Duration{36 * time.Hour, 25 * time.Hour, 47 * time.Hour, 7*24*time.Hour + time.Hour} {
		got := fillDays([]StatsJSON{{Group: "2026-10-29", Runs: 5}}, now.Add(-span), now)
		if last := got[len(got)-1]; last.Group != "2026-10-29" || last.Runs != 5 {
			t.Errorf("%v: last day %+v, want today with its 5 runs; days %v", span, last, got)
		}
		for i := 1; i < len(got); i++ {
			if got[i].Group <= got[i-1].Group {
				t.Errorf("%v: days out of order or repeated: %v", span, got)
			}
		}
	}
}

func TestChartBucket(t *testing.T) {
	day := 24 * time.Hour
	for _, tt := range []struct {
		span time.Duration
		want component.Grouping
	}{
		{7 * day, component.ByDay}, {29 * day, component.ByDay}, {32 * day, component.ByDay},
		{33 * day, component.ByWeek}, {180 * day, component.ByWeek},
		{200 * day, component.ByMonth}, {2000 * day, component.ByMonth},
	} {
		if got := chartBucket(tt.span); got != tt.want {
			t.Errorf("%v: %s, want %s", tt.span, got, tt.want)
		}
	}
}
