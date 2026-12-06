package lending

import (
	"context"
	"errors"
	"fmt"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
)

// matchWindowDays is how far from a payment's date the installment it pays may fall due when
// the installment is picked automatically.
const matchWindowDays = 15

// projectionLookahead is how many upcoming installments set the projection's day of the month:
// the latest day among them, so a due clamped to a short month does not move the others.
const projectionLookahead = 12

// scheduled is one installment of the schedule version in force at its due date.
type scheduled struct {
	From domain.Date // ValidFrom of the version it belongs to
	Inst domain.Installment
	Rate domain.AnnualRate
	Left int // installments left in its version, this one included
}

// installmentsInForce returns the installments of loan, each taken from the schedule version
// in force at its due date, in ascending due order.
func installmentsInForce(ctx context.Context, r app.Repos, loan domain.Loan) ([]scheduled, error) {
	starts, err := versionStarts(ctx, r, loan)
	if err != nil {
		return nil, err
	}
	var out []scheduled
	for i, from := range starts {
		sched, err := r.Loans().ScheduleAt(ctx, loan.ID, from)
		if err != nil {
			return nil, fmt.Errorf("schedule at %s: %w", from, err)
		}
		for j, inst := range sched.Installments {
			if inst.Due.Before(from) || (i+1 < len(starts) && !inst.Due.Before(starts[i+1])) {
				continue
			}
			out = append(out, scheduled{From: sched.ValidFrom, Inst: inst, Rate: sched.Rate, Left: len(sched.Installments) - j})
		}
	}
	return out, nil
}

// versionStarts returns the ValidFrom dates of the schedule versions of loan, ascending.
func versionStarts(ctx context.Context, r app.Repos, loan domain.Loan) ([]domain.Date, error) {
	events, err := r.Loans().ListEvents(ctx, loan.ID)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	starts := []domain.Date{loan.DisbursedOn}
	for _, e := range events {
		if e.EventDate.After(starts[len(starts)-1]) {
			starts = append(starts, e.EventDate)
		}
	}
	return starts, nil
}

// isPaid reports whether a transaction is linked to s.
func isPaid(ctx context.Context, r app.Repos, loanID domain.LoanID, s scheduled) (bool, error) {
	_, err := r.Loans().TransactionOfInstallment(ctx, loanID, s.From, s.Inst.Due)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, domain.ErrNotFound):
		return false, nil
	default:
		return false, fmt.Errorf("transaction of installment %s: %w", s.Inst.Due, err)
	}
}

// newProjection builds the recurrence that projects upcoming, the installments of loan still to
// pay in due order: monthly on the debit account, for the amount of the first of them, from its
// due date to the last one. ok is false when nothing is left to pay. LoanID is loan.ID, which is
// zero for a loan not stored yet.
func newProjection(loan domain.Loan, upcoming []domain.Installment) (app.Recurrence, bool, error) {
	var first domain.Installment
	var total domain.Money
	i := 0
	for ; i < len(upcoming); i++ {
		t, err := upcoming[i].Total()
		if err != nil {
			return app.Recurrence{}, false, err
		}
		if !t.IsZero() {
			first, total = upcoming[i], t
			break
		}
	}
	if i == len(upcoming) {
		return app.Recurrence{}, false, nil
	}
	day := 0
	for _, inst := range upcoming[i:min(len(upcoming), i+projectionLookahead)] {
		day = max(day, inst.Due.Day())
	}
	rule, err := domain.NewRecurrenceRule(1, domain.RecurrenceMonths, day)
	if err != nil {
		return app.Recurrence{}, false, err
	}
	amount, err := total.Neg()
	if err != nil {
		return app.Recurrence{}, false, err
	}
	return app.Recurrence{
		AccountID: loan.DebitAccount, Description: installmentDescription(loan.Name), Amount: amount,
		Rule: rule, Start: first.Due, NextDate: first.Due, End: upcoming[len(upcoming)-1].Due, LoanID: loan.ID,
	}, true, nil
}

// projectionChange describes creating rec, the projection of a loan, for a plan.
func projectionChange(rec app.Recurrence, account string) app.Change {
	f := map[string]any{
		"account": account, "description": rec.Description, "day_of_month": rec.Rule.DayOfMonth,
		"start": rec.Start.String(), "end": rec.End.String(),
	}
	moneyFields(f, "amount", rec.Amount)
	return app.Change{
		Op: app.OpCreate, Entity: EntityRecurrence, Fields: f,
		Summary: fmt.Sprintf("project installments of %s monthly on %q from %s to %s", rec.Amount, account, rec.Start, rec.End),
	}
}

// projectionFrom builds the projection of the installments of loan due on or after from that
// no transaction pays yet; ok is false when none is left.
func projectionFrom(ctx context.Context, r app.Repos, loan domain.Loan, from domain.Date) (app.Recurrence, bool, error) {
	all, err := installmentsInForce(ctx, r, loan)
	if err != nil {
		return app.Recurrence{}, false, err
	}
	var upcoming []domain.Installment
	for _, s := range all {
		if s.Inst.Due.Before(from) {
			continue
		}
		paid, err := isPaid(ctx, r, loan.ID, s)
		if err != nil {
			return app.Recurrence{}, false, err
		}
		if !paid {
			upcoming = append(upcoming, s.Inst)
		}
	}
	return newProjection(loan, upcoming)
}

// projections returns the recurrences that project the installments of loanID, ended ones too.
func projections(ctx context.Context, r app.Repos, loanID domain.LoanID) ([]app.Recurrence, error) {
	all, err := r.Recurrences().List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list recurrences: %w", err)
	}
	var out []app.Recurrence
	for _, rec := range all {
		if rec.LoanID == loanID {
			out = append(out, rec)
		}
	}
	return out, nil
}

// replaceProjection ends the projections of loan the day before from, drops their pending
// transactions due from then on, and projects the installments in force from from on: a new
// schedule version changes the amounts, so the projection restarts from it.
func replaceProjection(ctx context.Context, r app.Repos, loan domain.Loan, from domain.Date) error {
	recs, err := projections(ctx, r, loan.ID)
	if err != nil {
		return err
	}
	end, err := from.AddDays(-1)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		pending, err := r.Recurrences().PendingOf(ctx, rec.ID)
		if err != nil {
			return fmt.Errorf("pending of recurrence %d: %w", rec.ID, err)
		}
		for _, tx := range pending {
			if dueOf(tx).Before(from) {
				continue
			}
			if err := r.Transactions().Delete(ctx, tx.ID); err != nil {
				return fmt.Errorf("delete projected installment %d: %w", tx.ID, err)
			}
		}
		if !rec.Start.Before(from) {
			if err := r.Recurrences().Delete(ctx, rec.ID); err != nil {
				return fmt.Errorf("delete projection %d: %w", rec.ID, err)
			}
			continue
		}
		if !rec.End.IsZero() && rec.End.Before(from) {
			continue
		}
		rec.End = end
		if !rec.NextDate.IsZero() && rec.NextDate.After(end) {
			rec.NextDate = domain.Date{}
		}
		if err := r.Recurrences().Update(ctx, rec); err != nil {
			return fmt.Errorf("end projection %d: %w", rec.ID, err)
		}
	}
	return insertProjection(ctx, r, loan, from)
}

// insertProjection stores the projection of loan from from on, when anything is left to pay.
func insertProjection(ctx context.Context, r app.Repos, loan domain.Loan, from domain.Date) error {
	rec, ok, err := projectionFrom(ctx, r, loan, from)
	if err != nil || !ok {
		return err
	}
	if _, err := r.Recurrences().Insert(ctx, rec); err != nil {
		return fmt.Errorf("create projection: %w", err)
	}
	return nil
}

// dueOf is the date a pending transaction falls due: its due date, else its date.
func dueOf(tx domain.Transaction) domain.Date {
	if !tx.DueDate.IsZero() {
		return tx.DueDate
	}
	return tx.Date
}

// projectedLoan returns the loan whose projection created tx; ok is false when tx is not a
// projected installment.
func projectedLoan(ctx context.Context, r app.Repos, tx domain.Transaction) (domain.LoanID, bool, error) {
	if tx.RecurrenceID == 0 {
		return 0, false, nil
	}
	rec, err := r.Recurrences().Get(ctx, app.RecurrenceID(tx.RecurrenceID))
	if errors.Is(err, domain.ErrNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("get recurrence %d: %w", tx.RecurrenceID, err)
	}
	return rec.LoanID, rec.LoanID != 0, nil
}

// pickInstallment returns the unpaid installment of loan a payment dated at pays: the one due on
// due when due is set, else the one due closest to at within matchWindowDays (the earlier on a
// tie). Installments in claimed are taken by other payments of the same batch.
func pickInstallment(
	ctx context.Context, r app.Repos, loan domain.Loan, at, due domain.Date, claimed map[domain.Date]bool,
) (scheduled, error) {
	all, err := installmentsInForce(ctx, r, loan)
	if err != nil {
		return scheduled{}, err
	}
	best, bestGap := -1, 0
	for i, s := range all {
		if claimed[s.Inst.Due] {
			continue
		}
		gap := dayGap(at, s.Inst.Due)
		if due.IsZero() && gap > matchWindowDays || !due.IsZero() && s.Inst.Due != due {
			continue
		}
		paid, err := isPaid(ctx, r, loan.ID, s)
		if err != nil {
			return scheduled{}, err
		}
		if !paid && (best < 0 || gap < bestGap) {
			best, bestGap = i, gap
		}
	}
	if best < 0 {
		if !due.IsZero() {
			return scheduled{}, invalid("due", fmt.Sprintf("loan %q has no unpaid installment due on %s", loan.Name, due))
		}
		return scheduled{}, invalid("transaction", fmt.Sprintf(
			"loan %q has no unpaid installment due within %d days of %s (use --due)", loan.Name, matchWindowDays, at))
	}
	return all[best], nil
}

// dayGap is the number of days between a and b, whatever their order.
func dayGap(a, b domain.Date) int {
	if b.Before(a) {
		a, b = b, a
	}
	n := 0
	for d := a; d.Before(b) && n <= matchWindowDays; n++ {
		next, err := d.AddDays(1)
		if err != nil {
			break
		}
		d = next
	}
	return n
}
