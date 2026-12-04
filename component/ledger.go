package component

import (
	"context"
	"time"

	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

// Outcome says what a pipeline run did with a payload.
type Outcome string

const (
	Optimized Outcome = "optimized"
	Unchanged Outcome = "unchanged"
	Bypassed  Outcome = "bypassed"
	Failed    Outcome = "error"
	// Rerequested is a run that was optimized, but the agent then asked for
	// the original (fetched it in full or ran the source again raw).
	Rerequested Outcome = "rerequested"
)

// Event is one payload's trip through a pipeline.
type Event struct {
	TS         time.Time
	Session    string // agent session, from the session attr
	Agent      string // agent name (claude-code, codex, …), from the agent attr
	Model      string // LLM model the output is for, from the model attr
	Command    string // what produced the payload, for reports ("go test", "fetch go.dev")
	Pipeline   string
	Key        string
	Route      string
	Optimizers []string
	RawTokens  int
	OutTokens  int
	Duration   time.Duration // time the pipeline took, not the command
	RawID      string
	Outcome    Outcome
	Filter     string // component that stopped optimization: bypassing filter, failing optimizer, "ledger"
	Reason     string // why it was not optimized: filter detail, optimizer error, unhandled types
	// Type is the content type detected before optimizing ("fs/code"); several
	// blocks give the sorted distinct types joined by "+"; empty = unknown.
	Type string
	// ExitCode, Run and Cwd describe the command itself; nil or empty = not
	// known (hooks see only its output, and older rows predate them).
	ExitCode *int
	Run      *time.Duration
	Cwd      string
	Steps    []Step // optimizers that changed the payload, in order
	// Output is the optimized text of an optimized run; ledgers may keep it
	// next to the original (RawID) so both can be compared.
	Output string
}

// Step is one optimizer's effect on a payload.
type Step struct {
	Optimizer string
	Family    string
	Dialect   string // content type(s) of the blocks it changed, e.g. "cloud/aws"
	RawTokens int    // before the step
	OutTokens int    // after the step
}

// FailureReason says why a source was marked as failing. The set is open:
// "gascoigne fail -reason" takes free text and ledgers keep whatever was
// written, so the constants name only the reasons code acts on or sets.
type FailureReason string

// Failure reasons.
const (
	ReasonError        FailureReason = "error"
	ReasonRawRequested FailureReason = "raw_requested"
	ReasonManual       FailureReason = "manual"
)

// FailureInfo summarizes a source's failure history.
type FailureInfo struct {
	Count  int
	Reason FailureReason
	Last   time.Time
}

// Stat aggregates events (or optimizer steps) of one group.
type Stat struct {
	Group     string
	Family    string  // optimizer family, for ByOptimizer
	Command   string  // for ByReason
	Outcome   Outcome // for ByReason and ByFamilyOutcome
	Reason    string  // latest reason, for ByReason
	Runs      int
	Optimized int
	Failed    int
	RawTokens int
	OutTokens int
	First     time.Time
	Last      time.Time
}

// Grouping names what Stats totals by. Raw input becomes a Grouping by
// conversion at the boundary; a ledger refuses one it does not know when asked.
type Grouping string

// Stats groupings.
const (
	ByRoute     Grouping = "route"
	BySession   Grouping = "session"
	ByFamily    Grouping = "family"    // optimizer family, from steps
	ByOptimizer Grouping = "optimizer" // single optimizer, from steps
	ByDialect   Grouping = "dialect"   // content type the optimizers changed, from steps
	ByCommand   Grouping = "command"
	ByOutcome   Grouping = "outcome" // optimized, unchanged, bypassed, rerequested, error
	// ByFamilyOutcome counts runs per optimizer family and outcome, from steps
	// (Stat.Family and Stat.Outcome): how often a family's results were
	// fetched raw afterwards. Live events only.
	ByFamilyOutcome Grouping = "family_outcome"
	ByAgent         Grouping = "agent"
	ByModel         Grouping = "model"
	ByDay           Grouping = "day"   // local time, YYYY-MM-DD
	ByWeek          Grouping = "week"  // ISO-like YYYY-Www (weeks start Monday)
	ByMonth         Grouping = "month" // YYYY-MM
	// ByReason groups runs that were not optimized by outcome, filter (or
	// optimizer for errors) and command, with the latest reason.
	ByReason   Grouping = "reason"
	ByPipeline Grouping = "pipeline" // pipeline the run went through (exec, hook, mcp, proxy, ...)
	ByType     Grouping = "type"     // content type detected before optimizing
)

// StatsQuery selects what Stats aggregates.
type StatsQuery struct {
	By      Grouping // ByRoute when empty
	Session string   // filters; empty = all
	Agent   string
	Model   string
	// Pipelines keeps runs of these pipelines; empty = all.
	Pipelines []string
	Since     time.Time // zero = all time
}

// Chronological reports time groupings, which sort by time, not savings.
func (q StatsQuery) Chronological() bool {
	return q.By == ByDay || q.By == ByWeek || q.By == ByMonth
}

func (s Stat) Saved() int { return s.RawTokens - s.OutTokens }

// StatsSource is the read side of a ledger that reports need.
type StatsSource interface {
	// Stats aggregates recorded events, biggest savings first.
	Stats(ctx context.Context, query StatsQuery) ([]Stat, error)
}

// Ledger is the extension contract the service relies on to keep originals
// retrievable and to learn which sources optimize badly.
type Ledger interface {
	SaveRaw(ctx context.Context, key string, data *payload.Payload) (id string, err error)
	GetRaw(ctx context.Context, id string) (key string, p *payload.Payload, err error)
	Record(ctx context.Context, ev Event) error
	MarkFailure(ctx context.Context, key string, reason FailureReason) error
	// Failures reports how often key optimized badly; zero Count when never.
	Failures(ctx context.Context, key string) (FailureInfo, error)
	StatsSource
}

// OutputHistory is implemented by ledgers that keep optimized outputs: what
// an agent was shown for a source, so a re-run can point at it.
type OutputHistory interface {
	// RecentOutputs returns outputs of the latest optimized runs of key in
	// session since the given time, newest first, at most limit.
	RecentOutputs(ctx context.Context, session, key string, since time.Time, limit int) ([]string, error)
}
