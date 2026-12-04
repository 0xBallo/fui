package main

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/0xballo/fui/pkg/fuiproto"
)

func TestParseEuroMinorUnits(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int64
	}{
		{name: "integer", value: "42", want: 4200},
		{name: "comma decimals", value: "-12,34", want: -1234},
		{name: "dot decimals", value: "1.2", want: 120},
		{name: "thousands and commas", value: "1.234,56", want: 123456},
		{name: "round half away from zero", value: "-1,235", want: -124},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseEuroMinorUnits(tc.value)
			if err != nil {
				t.Fatalf("parseEuroMinorUnits returned error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("parseEuroMinorUnits(%q) = %d, want %d", tc.value, got, tc.want)
			}
		})
	}
}

func TestParseWidibaDate(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "iso", value: "2025-04-10", want: "2025-04-10"},
		{name: "slash", value: "10/04/2025", want: "2025-04-10"},
		{name: "excel serial", value: "45757", want: "2025-04-10"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseWidibaDate(tc.value)
			if err != nil {
				t.Fatalf("parseWidibaDate returned error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("parseWidibaDate(%q) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

func TestHelperCoverage(t *testing.T) {
	if got := fallbackLatestDate([]widibaMovement{
		{date: "2025-01-01"},
		{date: "2025-01-03"},
		{date: "2025-01-02"},
	}); got != "2025-01-03" {
		t.Fatalf("fallbackLatestDate = %q", got)
	}

	errRecord := widibaError(7, "bad row", map[string]string{"k": "v"})
	if errRecord.Line != 7 || errRecord.Message != "bad row" {
		t.Fatalf("unexpected widibaError: %+v", errRecord)
	}

	if suffix := accountSuffix("IT00ABCD"); suffix != "abcd" {
		t.Fatalf("accountSuffix fallback = %q", suffix)
	}

	if _, err := parseSerialInt("not-a-number"); err == nil {
		t.Fatalf("expected parseSerialInt error")
	}
}

func TestWidibaSDDIDsDifferAcrossCollections(t *testing.T) {
	idx := map[string]int{}
	a := widibaMovementID("2026-09-02", "Addebito Diretto Sdd", "Addebito Sdd N. MND4471 Enel", -9000, idx)
	b := widibaMovementID("2026-10-02", "Addebito Diretto Sdd", "Addebito Sdd N. MND4471 Enel", -9110, idx)
	c := widibaMovementID("2026-10-02", "Addebito Diretto Sdd", "Addebito Sdd N. MND4471 Enel", -9110, idx)
	if a == b || b == c {
		t.Fatalf("ids collide: %q %q %q", a, b, c)
	}
}

func TestExtractPayeeStopsAtBankFields(t *testing.T) {
	tests := []struct {
		name        string
		description string
		want        string
	}{
		{name: "iban after name", description: "Bon. Ist. A1 A Favore Mario Rossi Iban It00x0000000000000000000000 Comm. Bon 0,00", want: "Mario Rossi"},
		{name: "mandate after name", description: "Addebito Sdd N. 1 A Favore Acme S.p.a.      Codice Mandato X1 Importo 4,00", want: "Acme S.p.a."},
		{name: "bic after ordering party", description: "Bon. Sepa 01 Del 03.12.26 Ord: Inps Bic: Bitaitrrxxx Ind:via Roma", want: "Inps"},
		{name: "commission after name", description: "Pagamento A Favore Acme Comm. Sct 0,00 Caus: 048", want: "Acme"},
		{name: "plain name", description: "Bon. Sepa. ABC123 A Favore ACME IT11A1234567890123456789012", want: "ACME"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractPayee(tc.description); got != tc.want {
				t.Fatalf("extractPayee(%q) = %q, want %q", tc.description, got, tc.want)
			}
		})
	}
}

func TestParseMovementRowEmptyDescriptionUsesCausale(t *testing.T) {
	columns := map[string]int{"DATACONT": 0, "DATAVAL": 1, "CAUSALE": 2, "DESCRIZIONE": 3, "IMPORTO": 4}
	row := []string{"06/10/2026", "06/10/2026", "Imposta Di Bollo Su Estratto Conto", "", "-8.60"}

	got, rowErr := parseMovementRow(row, 1, columns, map[string]int{})
	if rowErr != nil {
		t.Fatalf("parseMovementRow returned error: %+v", rowErr)
	}
	if got.description != "Imposta Di Bollo Su Estratto Conto" {
		t.Fatalf("description = %q, want the causale", got.description)
	}
}

func TestMaterializeMirrorsInternalDeposits(t *testing.T) {
	summary := widibaSummary{iban: "IT60X0542811101000000123456", opening: 0, closing: 0}
	movements := []widibaMovement{
		{date: "2026-01-02", causale: "Trasferimento A Linea Libera", amount: -1000, id: "a"},
		{date: "2026-01-03", causale: "Trasferimento Da Linea Libera", amount: 1000, id: "b"},
		{date: "2026-01-04", causale: "Apertura Linea Vincolata", amount: -500, id: "c"},
		{date: "2026-01-05", causale: "Liquidazione Linea Vincolata", amount: 500, id: "d"},
	}

	result := materializeWidiba(summary, movements, nil, nil)

	type tx struct{ Account, ID, Transfer string }
	var got []tx
	for _, record := range result.transactions {
		got = append(got, tx{record.Transaction.Account, record.Transaction.ID, record.Transaction.Transfer})
	}
	want := []tx{
		{"widiba-3456", "a", "linea-libera-a"},
		{lineaLiberaRef, "a-linea-libera", "linea-libera-a"},
		{"widiba-3456", "b", "linea-libera-b"},
		{lineaLiberaRef, "b-linea-libera", "linea-libera-b"},
		{"widiba-3456", "c", "linee-vincolate-c"},
		{lineeVincolateRef, "c-linee-vincolate", "linee-vincolate-c"},
		{"widiba-3456", "d", "linee-vincolate-d"},
		{lineeVincolateRef, "d-linee-vincolate", "linee-vincolate-d"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("transactions mismatch (-want +got):\n%s", diff)
	}

	var refs []string
	for _, account := range result.accounts {
		refs = append(refs, account.Ref)
	}
	if diff := cmp.Diff([]string{"widiba-3456", lineaLiberaRef, lineeVincolateRef}, refs); diff != "" {
		t.Fatalf("accounts mismatch (-want +got):\n%s", diff)
	}
	if len(result.errors) != 0 {
		t.Fatalf("unexpected errors: %+v", result.errors)
	}
}

func TestClassifyBankTransfersKeepsOnlyOwnAccounts(t *testing.T) {
	summary := widibaSummary{iban: "IT60X0542811101000000123456", holder: "Rossi Mario"}
	movements := []widibaMovement{
		{causale: "Bonifico In Entrata", payee: "Acme Spa", amount: 1000, kind: fuiproto.TransactionKindTransfer},
		{causale: "Pagamento Istantaneo", payee: "Luigi Bianchi", amount: -500, kind: fuiproto.TransactionKindTransfer},
		{causale: "Bonifico Estero In Uscita", payee: "Mario Rossi", amount: -700, kind: fuiproto.TransactionKindTransfer},
		{causale: "Bonifico In Entrata", payee: "Other", counterpartyIBAN: "IT60X0542811101000000123456", amount: 10, kind: fuiproto.TransactionKindTransfer},
		{causale: "Trasferimento A Linea Libera", amount: -100, kind: fuiproto.TransactionKindTransfer},
	}

	classifyBankTransfers(summary, movements)

	var got []fuiproto.TransactionKind
	for _, movement := range movements {
		got = append(got, movement.kind)
	}
	want := []fuiproto.TransactionKind{
		fuiproto.TransactionKindOther,
		fuiproto.TransactionKindPayment,
		fuiproto.TransactionKindTransfer,
		fuiproto.TransactionKindTransfer,
		fuiproto.TransactionKindTransfer,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("kinds mismatch (-want +got):\n%s", diff)
	}
}
