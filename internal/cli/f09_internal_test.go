package cli

import (
	"path/filepath"
	"testing"

	"github.com/0xballo/fui/internal/config"
)

// TestConfigInputErrorsExitUserError: a bad config key or value is user input (exit 1), while the
// same code path's I/O failures stay exit 2 (QA S01.B3).
func TestConfigInputErrorsExitUserError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, tc := range []struct{ key, value string }{
		{"month_start_day", "32"}, {"nokey", "x"}, {"currency", "EURO"}, {"modules.enabled", "core,teleport"},
	} {
		err := config.SetInFile(path, tc.key, tc.value)
		if err == nil {
			t.Fatalf("SetInFile(%s=%s) succeeded", tc.key, tc.value)
		}
		if got := ExitCode(err); got != ExitUserError {
			t.Errorf("ExitCode(set %s=%s: %v) = %d, want %d", tc.key, tc.value, err, got, ExitUserError)
		}
	}
	cfg := &config.Config{}
	if _, err := cfg.Get("nokey"); ExitCode(err) != ExitUserError {
		t.Errorf("ExitCode(get nokey: %v) = %d, want %d", err, ExitCode(err), ExitUserError)
	}
}

// TestSimulateInvalidParamsExitUserError: engine parameter validation is user input (exit 1,
// invalid_value), with a message naming the offending parameter (QA S16.B2).
func TestSimulateInvalidParamsExitUserError(t *testing.T) {
	for name, args := range map[string][]string{
		"years":    {"investment", "--initial", "1000", "--years", "0", "--rate", "5"},
		"tax":      {"investment", "--initial", "1000", "--years", "5", "--rate", "5", "--tax", "101"},
		"cost":     {"investment", "--initial", "1000", "--years", "5", "--rate", "5", "--cost", "-1"},
		"loan":     {"cashflow", "--loan", "2027-02-01:0:4,5:5"},
		"negative": {"investment", "--initial", "-1000", "--years", "5", "--rate", "5"},
	} {
		t.Run(name, func(t *testing.T) {
			deps, svc, _ := newSimulateTest(t)
			cmd := NewSimulateCmd(deps, svc)
			cmd.SetArgs(args)
			cmd.SetOut(outBuf(deps))
			cmd.SetErr(outBuf(deps))
			err := cmd.Execute()
			if err == nil {
				t.Fatal("want an error")
			}
			if got := ExitCode(err); got != ExitUserError {
				t.Errorf("ExitCode(%v) = %d, want %d", err, got, ExitUserError)
			}
		})
	}
}
