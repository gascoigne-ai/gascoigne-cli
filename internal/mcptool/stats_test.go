package mcptool

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gascoigne-ai/gascoigne-cli/component"
)

// The JSON of a stats report is a wire format: grouping and outcome are plain
// strings in it. Only untyped literals here, so the test pins it across type changes.
func TestReportJSONOfOutcomeAndGrouping(t *testing.T) {
	ts := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name  string
		query component.StatsQuery
		by    string
	}{
		{"empty means route", component.StatsQuery{}, "route"},
		{"reason", component.StatsQuery{By: "reason"}, "reason"},
		{"unknown is kept", component.StatsQuery{By: "nonsense"}, "nonsense"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(Report(tt.query, []component.Stat{
				{Group: "npm", Command: "npm install", Outcome: "error", Reason: "npm: boom", Runs: 1, Failed: 1, RawTokens: 50, OutTokens: 50, First: ts, Last: ts},
			}))
			want := `{"by":"` + tt.by + `","groups":[{"group":"npm","command":"npm install","outcome":"error","reason":"npm: boom",` +
				`"runs":1,"optimized":0,"failed":1,"raw_tokens":50,"out_tokens":50,"saved_tokens":0,"saved_pct":0,"first":"2026-10-01T12:00:00Z","last":"2026-10-01T12:00:00Z"}],` +
				`"total":{"group":"total","runs":1,"optimized":0,"failed":1,"raw_tokens":50,"out_tokens":50,"saved_tokens":0,"saved_pct":0}}`
			if err != nil || string(got) != want {
				t.Errorf("got  %s, %v\nwant %s", got, err, want)
			}
		})
	}
}
