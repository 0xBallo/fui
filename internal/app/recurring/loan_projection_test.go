package recurring_test

import (
	"context"
	"errors"
	"testing"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/recurring"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// seedProjection stores a loan and the recurrence that projects its installments, with one
// pending occurrence, and returns the recurrence and the occurrence.
func seedProjection(t *testing.T, e env) (app.Recurrence, domain.Transaction) {
	t.Helper()
	ctx := context.Background()
	var rec app.Recurrence
	var tx domain.Transaction
	err := e.store.WithTx(ctx, func(r app.Repos) error {
		liab, err := r.Accounts().Insert(ctx, domain.Account{
			Name: "Mutuo", Kind: domain.AccountLoan, Currency: money(0).Currency(), OpeningBalance: money(-120_000),
			OpenedOn: must(domain.ParseDate("2026-01-01")),
		})
		if err != nil {
			return err
		}
		loan, err := r.Loans().Insert(ctx, domain.Loan{
			Name: "Mutuo", LiabilityAccountID: liab.ID, Kind: domain.LoanKindMortgage, Principal: money(120_000),
			DisbursedOn: must(domain.ParseDate("2026-01-01")), TermMonths: 12, RateType: domain.RateTypeFixed,
			DebitAccount: e.acct.ID,
		})
		if err != nil {
			return err
		}
		rec, err = r.Recurrences().Insert(ctx, app.Recurrence{
			AccountID: e.acct.ID, Description: "Mutuo installment", Amount: money(-10_200),
			Rule:  must(domain.NewRecurrenceRule(1, domain.RecurrenceMonths, 1)),
			Start: must(domain.ParseDate("2026-02-01")), NextDate: must(domain.ParseDate("2026-02-01")),
			End: must(domain.ParseDate("2027-01-01")), LoanID: loan.ID,
		})
		if err != nil {
			return err
		}
		tx, err = r.Transactions().Insert(ctx, domain.Transaction{
			AccountID: e.acct.ID, Date: must(domain.ParseDate("2026-01-01")), DueDate: must(domain.ParseDate("2026-01-01")),
			Amount: money(-10_200), Status: domain.StatusPending, Kind: domain.KindPayment,
			Description: "Mutuo installment", RecurrenceID: domain.RecurrenceID(rec.ID),
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec, tx
}

func TestLoanProjectionGuards(t *testing.T) {
	e := newEnv(t)
	rec, tx := seedProjection(t, e)
	ctx := context.Background()
	withLoans := must(module.Validate([]module.ID{module.Core, module.Recurring, module.Loans}))
	noLoans := must(module.Validate([]module.ID{module.Core, module.Recurring}))

	if _, err := e.svc.PlanRemove(ctx, withLoans, rec.ID); !errors.Is(err, &domain.Error{Code: domain.CodeInvalidValue}) {
		t.Errorf("remove projection err = %v, want invalid value", err)
	}
	if _, err := e.svc.PlanConfirm(ctx, withLoans, tx.ID); !errors.Is(err, &domain.Error{Code: domain.CodeInvalidValue}) {
		t.Errorf("plain confirm of a projected installment err = %v, want invalid value", err)
	}
	p, err := e.svc.PlanRun(ctx, noLoans, recurring.RunRequest{Until: "2026-03-01"})
	if err != nil || len(p.Created) != 0 {
		t.Errorf("run without loans = %d created, %v; want none", len(p.Created), err)
	}
	p, err = e.svc.PlanRun(ctx, withLoans, recurring.RunRequest{Until: "2026-03-01"})
	if err != nil || len(p.Created) != 2 {
		t.Errorf("run with loans = %d created, %v; want 2", len(p.Created), err)
	}
}
