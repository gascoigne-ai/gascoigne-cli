package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/extension/ledger"
)

// gascoigne fail -reason takes free text and keeps it; without it the reason is manual.
func TestFailKeepsTheReasonGiven(t *testing.T) {
	sandbox(t)
	t.Setenv("GASCOIGNE_SERVER", "off")
	path := filepath.Join(t.TempDir(), "l.db")
	t.Setenv(ledger.EnvPath, path)
	for _, tt := range []struct {
		name, key, want string
		args            []string
	}{
		{"default", "cmd:ls", "manual", nil},
		{"free text", "cmd:go test", "lost the failing line", []string{"-reason", "lost the failing line"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := cmdFail(t.Context(), append(tt.args, tt.key)); err != nil {
				t.Fatal(err)
			}
			store := ledger.New(&ledger.Config{Path: path})
			if err := store.Start(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			defer store.Shutdown(t.Context())
			if info, err := store.Failures(t.Context(), tt.key); err != nil || fmt.Sprint(info.Reason) != tt.want {
				t.Errorf("Failures = %+v, %v", info, err)
			}
		})
	}
}
