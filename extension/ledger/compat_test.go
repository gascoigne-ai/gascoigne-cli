package ledger

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/component"
)

// The failure reason is an open set: gascoigne fail -reason takes free text and
// existing rows hold anything, so it is stored and read back byte for byte.
// fmt.Sprint and untyped constants only, so the test pins the format across type changes.
func TestFailureReasonKeepsFreeText(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	for _, tt := range []struct{ key, reason string }{
		{"cmd:known", "raw_requested"},
		{"cmd:free", "Flaky output, see notes: ünïcode"},
		{"cmd:empty", ""},
	} {
		if err := l.db.Create(&failure{Key: tt.key, Count: 1, LastTS: 1, Reason: tt.reason}).Error; err != nil {
			t.Fatal(err)
		}
		if info, err := l.Failures(ctx, tt.key); err != nil || fmt.Sprint(info.Reason) != tt.reason {
			t.Errorf("existing row %s: Failures = %+v, %v", tt.key, info, err)
		}
	}
	const free = "typed by hand: 100% wrong"
	for range 2 { // insert, then the update on conflict
		if err := l.MarkFailure(ctx, "cmd:hand", free); err != nil {
			t.Fatal(err)
		}
		if info, err := l.Failures(ctx, "cmd:hand"); err != nil || info.Reason != free {
			t.Fatalf("Failures = %+v, %v", info, err)
		}
		var stored string
		if err := l.db.Raw("SELECT reason FROM failures WHERE key = 'cmd:hand'").Scan(&stored).Error; err != nil || stored != free {
			t.Fatalf("stored reason = %q, %v", stored, err)
		}
	}
	list, err := l.FailureList(ctx)
	if err != nil || len(list) != 4 || list[0].Key != "cmd:hand" || list[0].Reason != free {
		t.Fatalf("FailureList = %+v, %v", list, err)
	}
}

// An unknown grouping is refused when the query runs, with the name asked for,
// and an empty one means by route.
func TestStatsGroupingAtRunTime(t *testing.T) {
	l := start(t, &Config{Path: filepath.Join(t.TempDir(), "l.db")})
	ctx := t.Context()
	if err := l.Record(ctx, component.Event{Route: "default", Outcome: component.Optimized, RawTokens: 10, OutTokens: 4}); err != nil {
		t.Fatal(err)
	}
	for _, query := range []component.StatsQuery{{By: "nonsense"}, {By: "nonsense", Session: "s1"}} {
		_, err := l.Stats(ctx, query)
		if err == nil || err.Error() != `stats: unknown grouping "nonsense"` {
			t.Errorf("%+v: err = %v", query, err)
		}
	}
	stats, err := l.Stats(ctx, component.StatsQuery{})
	if err != nil || len(stats) != 1 || stats[0].Group != "default" {
		t.Errorf("empty grouping: %+v, %v", stats, err)
	}
}
