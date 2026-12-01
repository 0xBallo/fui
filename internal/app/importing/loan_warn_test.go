package importing_test

import (
	"context"
	"strings"
	"testing"

	"github.com/0xballo/fui/internal/app/importing"
	"github.com/0xballo/fui/pkg/fuiproto"
)

// A schedule the plan skips is reported by the apply too, not only by the preview.
func TestApplyReportsSkippedSchedule(t *testing.T) {
	cases := map[string]struct {
		mod  func(*fuiproto.ScheduleRecord)
		want string
	}{
		"zero rate":    {func(s *fuiproto.ScheduleRecord) { s.Rate = 0 }, "rate"},
		"missing kind": {func(s *fuiproto.ScheduleRecord) { s.Kind = "" }, "lacks kind"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(nil)
			recs := newLoanStream()
			tc.mod(recs[2].Schedule)
			p := e.plan(t, stream("fui", "", recs...), createAccounts, loansOn)
			res, err := e.svc.ApplyImport(context.Background(), p)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, w := range res.Warnings {
				got = append(got, w.Message)
			}
			if !strings.Contains(strings.Join(got, "\n"), tc.want) {
				t.Fatalf("warnings = %q, want one containing %q", got, tc.want)
			}
			if len(e.storedLoans(t)) != 0 {
				t.Fatal("loan created")
			}
		})
	}
}

var _ = importing.ImportResult{}
