package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/pkg/fuiproto"
)

func writeStream(t *testing.T, recs []fuiproto.Record) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.fui.jsonl")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	enc := fuiproto.NewJSONLEncoder(fh)
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// A full fui/1 stream given to loan add --import must be well-formed.
func TestParseInstallmentsFileValidatesStream(t *testing.T) {
	eur, err := domain.ParseCurrency("EUR")
	if err != nil {
		t.Fatal(err)
	}
	meta := fuiproto.Record{Type: fuiproto.RecordTypeMeta, Meta: &fuiproto.MetaRecord{Protocol: "fui/1", Connector: "test", Version: "1"}}
	acct := func(kind fuiproto.AccountKind) fuiproto.Record {
		return fuiproto.Record{Type: fuiproto.RecordTypeAccount, Account: &fuiproto.AccountRecord{Ref: "l", Name: "L", Kind: kind, Currency: "EUR"}}
	}
	sched := fuiproto.Record{Type: fuiproto.RecordTypeSchedule, Schedule: &fuiproto.ScheduleRecord{
		Account: "l", ValidFrom: "2026-01-01", Rate: 300, RateType: fuiproto.RateTypeFixed,
	}}
	inst := fuiproto.Record{Type: fuiproto.RecordTypeInstallment, Installment: &fuiproto.InstallmentRecord{
		Account: "l", DueDate: "2026-02-01", Principal: 100, Remaining: 0,
	}}
	end := func(n int) fuiproto.Record {
		return fuiproto.Record{Type: fuiproto.RecordTypeEnd, End: &fuiproto.EndRecord{Transactions: n}}
	}
	cases := map[string]struct {
		recs    []fuiproto.Record
		wantErr string
	}{
		"valid":              {[]fuiproto.Record{meta, acct(fuiproto.AccountKindLoan), sched, inst, end(0)}, ""},
		"bare installments":  {[]fuiproto.Record{inst}, ""},
		"no end":             {[]fuiproto.Record{meta, acct(fuiproto.AccountKindLoan), sched, inst}, "missing end"},
		"wrong order":        {[]fuiproto.Record{meta, acct(fuiproto.AccountKindLoan), inst, sched, end(0)}, "before schedule"},
		"end count":          {[]fuiproto.Record{meta, acct(fuiproto.AccountKindLoan), sched, inst, end(3)}, "end counters"},
		"schedule on a cash": {[]fuiproto.Record{meta, acct(fuiproto.AccountKindChecking), sched, inst, end(0)}, "invalid stream"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseInstallmentsFile(writeStream(t, tc.recs), eur)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}
