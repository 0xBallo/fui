package lending_test

import (
	"context"
	"errors"
	"testing"

	"github.com/0xballo/fui/internal/app/lending"
	"github.com/0xballo/fui/internal/domain"
)

func (e env) event(t tb, req lending.EventRequest) (lending.EventPlan, error) {
	t.Helper()
	ctx := context.Background()
	p, err := e.svc.PlanEvent(ctx, e.on, req)
	if err != nil {
		return p, err
	}
	return p, e.svc.ApplyEvent(ctx, p)
}

// An event keeps the cadence of the plan it replaces and leaves one pending installment per month.
func TestEventKeepsCadenceAndReplacesPending(t *testing.T) {
	e := newEnv(t)
	req := addReq()
	req.Disbursed = "2025-03-31"
	req.TermMonths = 24
	req.Name = "V"
	e.add(t, req)
	e.generate(t, "2026-01-15")
	before := len(e.pending(t))
	if before == 0 {
		t.Fatal("no pending installments before the event")
	}

	p, err := e.event(t, lending.EventRequest{Loan: "V", Kind: "rate_change", Date: "2025-06-01", Rate: "6,1"})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	if got := p.Schedule.Installments[0].Due.String(); got != "2025-06-30" {
		t.Errorf("first new due = %s, want 2025-06-30", got)
	}
	if got := p.Schedule.Installments[1].Due.String(); got != "2025-07-31" {
		t.Errorf("second new due = %s, want 2025-07-31", got)
	}
	if n := len(p.Schedule.Installments); n != 22 {
		t.Errorf("new installments = %d, want 22", n)
	}
	last := p.Schedule.Installments[len(p.Schedule.Installments)-1].Due.String()
	if last != "2027-03-31" {
		t.Errorf("last due = %s, want 2027-03-31", last)
	}

	e.generate(t, "2026-01-15")
	seen := map[domain.Date]int{}
	for _, tx := range e.pending(t) {
		seen[tx.Date]++
	}
	for d, n := range seen {
		if n != 1 {
			t.Errorf("%d pending installments on %s, want 1", n, d)
		}
	}
	if len(seen) != before {
		t.Errorf("pending months = %d, want %d", len(seen), before)
	}
}

func TestEventRequiresDate(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	_, err := e.svc.PlanEvent(context.Background(), e.on, lending.EventRequest{Loan: "Mortgage", Kind: "rate_change", Rate: "2,8"})
	if !errors.Is(err, domain.ErrMissingField) {
		t.Fatalf("err = %v, want missing_field", err)
	}
}

func TestPrepaymentAboveResidualRejected(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	_, err := e.svc.PlanEvent(context.Background(), e.on, lending.EventRequest{
		Loan: "Mortgage", Kind: "prepayment", Date: "2026-03-01", Prepaid: "999999.99", Mode: "reduce_term",
	})
	if !errors.Is(err, domain.ErrInvalidValue) {
		t.Fatalf("err = %v, want invalid_value", err)
	}
}

func TestLoanAccountCannotBeDebitAccount(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	req := addReq()
	req.Name, req.Debit = "Second", "Mortgage"
	_, err := e.svc.PlanAdd(context.Background(), e.on, req)
	if !errors.Is(err, domain.ErrInvalidValue) {
		t.Fatalf("err = %v, want invalid_value", err)
	}
}
