package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestAddSpecExample is the exact example from the functional spec ("Uso con agenti AI"):
// fui add -12,50 Esselunga -c Spesa -a Contanti. It must parse "-12,50" as the amount, not as an
// unknown shorthand flag chain, and create an outflow transaction on Contanti/Spesa.
func TestAddSpecExample(t *testing.T) {
	h := newHarness(t)
	h.useItalianLocale()
	h.account("Contanti", "cash", "EUR", "0")
	h.category("Spesa", "expense")

	out, _ := h.mustRun("add", "-12,50", "Esselunga", "-c", "Spesa", "-a", "Contanti", "--json")

	var got struct {
		Amount      int64  `json:"amount"`
		Currency    string `json:"currency"`
		Account     string `json:"account"`
		Category    string `json:"category"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("unmarshal output %q: %v", out, err)
	}
	if got.Amount != -1250 || got.Currency != "EUR" {
		t.Errorf("amount/currency = %d %s, want -1250 EUR", got.Amount, got.Currency)
	}
	if got.Account != "Contanti" || got.Category != "Spesa" || got.Description != "Esselunga" {
		t.Errorf("account/category/description = %q/%q/%q, want Contanti/Spesa/Esselunga",
			got.Account, got.Category, got.Description)
	}
}

// TestAddDoubleDashEscapesAmount covers "fui add -- -12,50 ..." as an alternative to relying on
// splitLeadingPositional's own detection of the leading amount token.
func TestAddDoubleDashEscapesAmount(t *testing.T) {
	h := newHarness(t)
	h.useItalianLocale()
	h.account("Checking", "checking", "EUR", "0")

	out, _ := h.mustRun("add", "--", "-12,50", "Cash", "withdrawal", "-a", "Checking", "--json")
	if !strings.Contains(out, `"amount":-1250`) {
		t.Errorf("output = %q, want amount -1250", out)
	}
}

// TestAddMissingAccountFailsWithMissingField: without a TTY and without --no-input even set
// explicitly, a required field that is empty and cannot be prompted for fails missing_field.
func TestAddMissingAccountFailsWithMissingField(t *testing.T) {
	h := newHarness(t)
	_, stderr, code := h.run("add", "10", "Salary", "--json")
	if code != 1 {
		t.Fatalf("exit = %d, want 1; stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "missing_field") {
		t.Errorf("stderr = %q, want missing_field", stderr)
	}
}

// TestAddFlagOrder covers flags before the amount, before and after "--", and descriptions that
// start with "-" (QA S02.B1, S03.B2/B3, S10.B1, S11.B3).
func TestAddFlagOrder(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantAmount string
		wantDesc   string
	}{
		{"flags before amount", []string{"-a", "Checking", "21,00", "Stip"}, `"amount":2100`, `"description":"Stip"`},
		{"flags before double dash", []string{"-a", "Checking", "-c", "Groceries", "--", "-12,50", "Esselunga"}, `"amount":-1250`, `"category":"Groceries"`},
		{"long flag before negative amount", []string{"--date", "2026-08-01", "-a", "Checking", "-12,50", "Esselunga"}, `"amount":-1250`, `"description":"Esselunga"`},
		{"flags on both sides", []string{"-a", "Checking", "--", "-5", "x", "--date", "2026-08-01"}, `"amount":-500`, `"date":"2026-08-01"`},
		{"description starting with dash", []string{"--", "-5", "- rimborso cena", "-a", "Checking"}, `"amount":-500`, `"description":"- rimborso cena"`},
		{"description word starting with dash letter", []string{"-5", "-rimborso", "-a", "Checking"}, `"amount":-500`, `"description":"-rimborso"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.useItalianLocale()
			h.account("Checking", "checking", "EUR", "0")
			h.category("Groceries", "expense")
			out, stderr, code := h.run(append([]string{"add", "--json"}, tc.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d; stderr=%s", code, stderr)
			}
			if !strings.Contains(out, tc.wantAmount) || !strings.Contains(out, tc.wantDesc) {
				t.Errorf("output = %q, want %s and %s", out, tc.wantAmount, tc.wantDesc)
			}
		})
	}
}

// TestAddUnknownFlagAndJSONError: an unknown long flag is a usage error and flags placed before
// the amount still select the JSON error format (S03.B2).
func TestAddUnknownFlagAndJSONError(t *testing.T) {
	h := newHarness(t)
	h.account("Cash", "cash", "EUR", "0")
	_, stderr, code := h.run("add", "--json", "-a", "Nope", "--", "-5", "x")
	if code != 1 || !strings.Contains(stderr, `{"error"`) {
		t.Errorf("exit=%d stderr=%q, want exit 1 and a JSON error", code, stderr)
	}
	_, stderr, code = h.run("add", "--bogus", "-5")
	if code != 1 || !strings.Contains(stderr, "unknown flag") {
		t.Errorf("exit=%d stderr=%q, want exit 1 unknown flag", code, stderr)
	}
}
