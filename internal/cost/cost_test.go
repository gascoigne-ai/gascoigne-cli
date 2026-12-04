package cost

import (
	"math"
	"testing"
)

func TestLookup(t *testing.T) {
	tests := []struct{ in, want string }{
		{"claude-opus-5-5", "claude-opus-5-5"},
		{"claude-opus-5-5[1m]", "claude-opus-5-5"},
		{"Claude-Sonnet-5-5", "claude-sonnet-5-5"},
		{"claude-sonnet-5", "claude-sonnet-5"},
		{"gpt-5.4-mini-2026-03-01", "gpt-5.4-mini"},
		{"gpt-5.3-codex", "gpt-5.3-codex"},
		{"gemini-3.1-pro-preview", "gemini-3.1-pro"},
		// Variants priced apart must not fall back to their base model's prefix.
		{"gpt-5.5-pro", "gpt-5.5-pro"},
		{"gpt-5.6-terra", "gpt-5.6-terra"},
		{"gemini-2.5-flash-lite", "gemini-2.5-flash-lite"},
		{"claude-haiku-5-5", "claude-haiku-5-5"},
		{"gpt-6.1-sol", "gpt-6.1-sol"},
		{"gpt-6.1-terra", "gpt-6.1-terra"},
		{"gpt-5.6-cyber", "gpt-5.6-cyber"},
		{"gemini-4-argon", "gemini-4-argon"},
		{"claude-fable-5-2", "claude-fable-5-2"},
		{"claude-mythos-5-2", "claude-mythos-5-2"},
		{"gpt-6-cyber", "gpt-6-cyber"},
		{"gpt-6-rosalind", "gpt-6-rosalind"},
		{"gpt-6-astra-law", "gpt-6-astra-law"},
		{"gemini-4-carbon", "gemini-4-carbon"},
		{"gemini-4-hydrogen", "gemini-4-hydrogen"},
		{"gemini-3-flash-preview", "gemini-3-flash"},
		// Old models answer to their dated IDs, and the shorter claude-opus-4 must not
		// take the versioned ones.
		{"claude-opus-4-20250514", "claude-opus-4"},
		{"claude-opus-4-1-20250805", "claude-opus-4-1"},
		{"claude-opus-4-8", "claude-opus-4-8"},
		{"claude-sonnet-4-20250514", "claude-sonnet-4"},
		{"claude-sonnet-4-6", "claude-sonnet-4-6"},
		{"claude-3-5-haiku-20241022", "claude-3-5-haiku"},
		{"llama-4", ""},
	}
	for _, tt := range tests {
		m, ok := Lookup(tt.in)
		if m.ID != tt.want || ok != (tt.want != "") {
			t.Errorf("Lookup(%q) = %q, %v; want %q", tt.in, m.ID, ok, tt.want)
		}
	}
}

func TestPricesThatMovedInTheDecemberRefresh(t *testing.T) {
	tests := []struct {
		id                                   string
		input, output, cacheWrite, cacheRead float64
	}{
		{"gpt-5.6-sol", 5, 30, 6.25, 0.50},
		{"gpt-6-rosalind", 10, 50, 12.50, 1.00},
		{"gemini-4-carbon", 4, 20, 4, 0.20},
		{"gemini-4-argon", 4, 20, 4, 0.20},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			want := Model{ID: tt.id, Input: tt.input, Output: tt.output, CacheWrite: tt.cacheWrite, CacheRead: tt.cacheRead}
			got, _ := Lookup(tt.id)
			want.Tokenizer = got.Tokenizer
			if got != want {
				t.Fatalf("Lookup(%q) = %+v, want %+v", tt.id, got, want)
			}
		})
	}
}

func TestEveryModelHasATokenizerAndAgentDefaultsExist(t *testing.T) {
	for _, m := range Models {
		if _, ok := Tokenizers[m.Tokenizer]; !ok {
			t.Errorf("%s: unknown tokenizer %q", m.ID, m.Tokenizer)
		}
		if m.CacheRead > m.Input || m.CacheWrite < m.Input {
			t.Errorf("%s: cache prices out of order: %+v", m.ID, m)
		}
	}
	for agent, id := range AgentModels {
		if _, ok := Lookup(id); !ok {
			t.Errorf("agent %s defaults to unknown model %q", agent, id)
		}
	}
}

func TestEstimate(t *testing.T) {
	m, _ := Lookup("claude-opus-5-5") // $4 input, $5 write, $0.20 read
	s := Estimate(m, 1_000_000, Context{Rereads: 10, Miss: 0})
	if s.ModelTokens != 1_580_000 || !near(s.FirstRead, 1.58*5) || !near(s.InContext, 1.58*(5+10*0.20)) {
		t.Fatalf("got %+v", s)
	}
	g, _ := Lookup("gpt-5.5") // no write premium: first read at input price
	if s := Estimate(g, 1_000_000, Context{Rereads: 1, Miss: 1}); !near(s.FirstRead, 5) || !near(s.InContext, 10) {
		t.Fatalf("missed cache should pay input again: %+v", s)
	}
}

func TestFamily(t *testing.T) {
	tests := []struct{ id, want string }{
		{"claude-opus-5-5", "claude"},
		{"claude-opus-4-6", "claude"}, // legacy tokenizer, same family
		{"gpt-5.3-codex", "gpt"},
		{"gemini-3.1-pro", "gemini"},
		{"llama-4", "other"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if got := (Model{ID: tt.id}).Family(); got != tt.want {
				t.Fatalf("Family(%q) = %q, want %q", tt.id, got, tt.want)
			}
		})
	}
	m, _ := Lookup("claude-opus-4-6")
	if s := Estimate(m, 1000, Context{}); s.Family != "claude" || s.Tokenizer != "claude-legacy" {
		t.Fatalf("got %+v", s)
	}
}

func near(left, right float64) bool { return math.Abs(left-right) < 1e-9 }
