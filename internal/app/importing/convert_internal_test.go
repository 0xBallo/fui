package importing

import (
	"testing"

	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/pkg/fuiproto"
)

func TestConvertKeepsDescriptionNewline(t *testing.T) {
	cur, err := domain.ParseCurrency("EUR")
	if err != nil {
		t.Fatal(err)
	}
	rec := &fuiproto.TransactionRecord{
		Account: "a", ID: "1", Date: "2026-11-01", Amount: -100, Currency: "EUR",
		Description: " Line one\nline two  ", Status: fuiproto.TransactionStatusBooked,
	}
	tx, err := convert(rec, &acctInfo{cur: cur, id: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Line one\nline two"; tx.Description != want {
		t.Fatalf("Description = %q, want %q", tx.Description, want)
	}
}
