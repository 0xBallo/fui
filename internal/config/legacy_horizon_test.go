package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetInFileReadsLegacyIntegerHorizon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[forecast]\nhorizon = 90\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetInFile(path, "currency", "EUR"); err != nil {
		t.Fatalf("SetInFile with legacy integer horizon: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "'90d'") {
		t.Fatalf("config after save = %q, want horizon rewritten as '90d'", got)
	}
}
