package cli

import "testing"

func TestParseCustomModulesInvalidIsUserError(t *testing.T) {
	for _, raw := range []string{"core,teleport", "core,loans", "core,crypto", "budget"} {
		_, err := parseCustomModules(raw)
		if err == nil {
			t.Fatalf("parseCustomModules(%q): want error", raw)
		}
		if got := ExitCode(err); got != ExitUserError {
			t.Errorf("parseCustomModules(%q): exit code %d, want %d", raw, got, ExitUserError)
		}
	}
}
