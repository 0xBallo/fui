package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetInFileRejectsInvalidProfileValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, kv := range [][2]string{
		{"import.profiles.p.date_column", "Date"},
		{"import.profiles.p.description_column", "Desc"},
		{"import.profiles.p.amount_column", "Amount"},
		{"import.profiles.p.date_format", "DD/MM/YYYY"},
	} {
		if err := SetInFile(path, kv[0], kv[1]); err != nil {
			t.Fatalf("SetInFile(%s): %v", kv[0], err)
		}
	}
	err := SetInFile(path, "import.profiles.p.date_format", "")
	if err == nil || !strings.Contains(err.Error(), "date_format") {
		t.Fatalf("SetInFile empty date_format = %v, want error naming the key", err)
	}
	// The file must still be usable.
	if err := SetInFile(path, "currency", "EUR"); err != nil {
		t.Fatalf("config unusable after rejected set: %v", err)
	}
}

func TestSetInFileRefusesUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("currency = \"EUR\"\nnot_a_key = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := SetInFile(path, "currency", "USD")
	if err == nil || !strings.Contains(err.Error(), "not_a_key") {
		t.Fatalf("SetInFile = %v, want error naming not_a_key", err)
	}
}
