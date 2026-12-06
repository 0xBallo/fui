package lending

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// PendingKind tells what a confirmed pending transaction was.
type PendingKind string

// The kinds of pending transaction ConfirmPending can book.
const (
	PendingRecurrence  PendingKind = "recurrence"
	PendingInstallment PendingKind = "installment"
)

// PendingConfirmed is the outcome of ConfirmPending. Warnings and ProposedRate are only set for
// installments whose debited amount differs from the schedule.
type PendingConfirmed struct {
	Kind         PendingKind
	Warnings     []string
	ProposedRate domain.AnnualRate
}

// ConfirmWithin plans and applies the confirmation of the loan installment transaction txID
// inside the caller's repos, so it joins the caller's database transaction. The transaction may
// be pending or already booked (the importer books it first); it must be linked to an installment.
func ConfirmWithin(ctx context.Context, r app.Repos, txID domain.TransactionID) (ConfirmPlan, error) {
	tx, err := r.Transactions().Get(ctx, txID)
	if err != nil {
		return ConfirmPlan{}, fmt.Errorf("get transaction %d: %w", txID, err)
	}
	if tx.Amount.Sign() >= 0 {
		return ConfirmPlan{}, invalid("amount", "transaction is not a payment")
	}
	p, err := planConfirmTx(ctx, r, tx)
	if err != nil {
		return ConfirmPlan{}, err
	}
	if err := applyConfirm(ctx, r, p, nil); err != nil {
		return ConfirmPlan{}, err
	}
	return p, nil
}

// ConfirmPending books the pending transaction txID whatever generated it: a loan installment
// (needs the loans module) or a recurrence (needs the recurring module). Nothing is written on error.
func (s *Service) ConfirmPending(ctx context.Context, enabled module.Set, txID domain.TransactionID) (PendingConfirmed, error) {
	var linked, recurring bool
	err := s.store.Read(ctx, func(r app.Repos) error {
		tx, err := r.Transactions().Get(ctx, txID)
		if err != nil {
			return fmt.Errorf("get transaction %d: %w", txID, err)
		}
		_, err = r.Loans().InstallmentOfTransaction(ctx, txID)
		switch {
		case err == nil:
			linked = true
		case !errors.Is(err, domain.ErrNotFound):
			return fmt.Errorf("installment of transaction %d: %w", txID, err)
		}
		_, projected, err := projectedLoan(ctx, r, tx)
		if err != nil {
			return err
		}
		linked = linked || projected
		recurring = tx.RecurrenceID != 0
		return nil
	})
	if err != nil {
		return PendingConfirmed{}, err
	}
	switch {
	case linked:
		p, err := s.PlanConfirm(ctx, enabled, txID)
		if err != nil {
			return PendingConfirmed{}, err
		}
		if err := s.ApplyConfirm(ctx, p); err != nil {
			return PendingConfirmed{}, err
		}
		return PendingConfirmed{Kind: PendingInstallment, Warnings: p.Warnings, ProposedRate: p.ProposedRate}, nil
	case recurring && s.cfg.Recurring != nil:
		p, err := s.cfg.Recurring.PlanConfirm(ctx, enabled, txID)
		if err != nil {
			return PendingConfirmed{}, err
		}
		if err := s.cfg.Recurring.ApplyConfirm(ctx, p); err != nil {
			return PendingConfirmed{}, err
		}
		return PendingConfirmed{Kind: PendingRecurrence}, nil
	default:
		return PendingConfirmed{}, invalid("transaction", "transaction is not linked to a loan installment or a recurrence")
	}
}

// planConfirmTx builds the plan for tx, a payment linked to an installment or created by a loan
// projection; the latter is linked on apply to the unpaid installment it falls due with.
func planConfirmTx(ctx context.Context, r app.Repos, tx domain.Transaction) (ConfirmPlan, error) {
	infos, err := loanInfos(ctx, r)
	if err != nil {
		return ConfirmPlan{}, err
	}
	find := func(id domain.LoanID) (Info, error) {
		i := slices.IndexFunc(infos, func(in Info) bool { return in.Loan.ID == id })
		if i < 0 {
			return Info{}, fmt.Errorf("loan %d: %w", id, domain.ErrNotFound)
		}
		return infos[i], nil
	}
	cats, err := loadConfirmCategories(ctx, r)
	if err != nil {
		return ConfirmPlan{}, err
	}
	ref, err := r.Loans().InstallmentOfTransaction(ctx, tx.ID)
	if err == nil {
		info, err := find(ref.LoanID)
		if err != nil {
			return ConfirmPlan{}, err
		}
		s, err := linkedInstallment(ctx, r, info.Loan, ref)
		if err != nil {
			return ConfirmPlan{}, err
		}
		return buildConfirm(info, tx, s, cats)
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return ConfirmPlan{}, fmt.Errorf("installment of transaction %d: %w", tx.ID, err)
	}
	loanID, ok, err := projectedLoan(ctx, r, tx)
	if err != nil {
		return ConfirmPlan{}, err
	}
	if !ok {
		return ConfirmPlan{}, invalid("transaction", "transaction is not a loan installment")
	}
	info, err := find(loanID)
	if err != nil {
		return ConfirmPlan{}, err
	}
	s, err := pickInstallment(ctx, r, info.Loan, dueOf(tx), domain.Date{}, nil)
	if err != nil {
		return ConfirmPlan{}, err
	}
	p, err := buildConfirm(info, tx, s, cats)
	if err != nil {
		return ConfirmPlan{}, err
	}
	p.Link = &app.InstallmentRef{LoanID: info.Loan.ID, ScheduleFrom: s.From, Due: s.Inst.Due}
	return p, nil
}

// linkedInstallment returns the installment ref points to.
func linkedInstallment(ctx context.Context, r app.Repos, loan domain.Loan, ref app.InstallmentRef) (scheduled, error) {
	all, err := installmentsInForce(ctx, r, loan)
	if err != nil {
		return scheduled{}, err
	}
	j := slices.IndexFunc(all, func(s scheduled) bool { return s.From == ref.ScheduleFrom && s.Inst.Due == ref.Due })
	if j < 0 {
		return scheduled{}, invalid("due_date", fmt.Sprintf("no installment due on %s", ref.Due))
	}
	return all[j], nil
}

// applyConfirm stores the plan: the category when missing, the transfer legs, the booked
// original transaction and the interest expense. A non-nil clock journals the write for undo;
// the importer passes nil because its confirmation is undone with the import batch.
func applyConfirm(ctx context.Context, r app.Repos, p ConfirmPlan, clock app.Clock) error {
	if clock == nil {
		return storeConfirm(ctx, r, p, nil)
	}
	j, err := app.BeginJournal(ctx, r, p.Principal.ID)
	if err != nil {
		return err
	}
	if err := storeConfirm(ctx, r, p, j); err != nil {
		return err
	}
	return j.Commit(ctx, r, clock, app.OpKindLoanConfirm)
}

// storeConfirm writes the plan, tracking the rows it creates in j when j is not nil.
func storeConfirm(ctx context.Context, r app.Repos, p ConfirmPlan, j *app.Journal) error {
	out, in, exp, fee := p.Principal, p.In, p.Expense, p.Fee
	cat, feeCat, err := storeConfirmCategories(ctx, r, p)
	if err != nil {
		return err
	}
	if out.Kind == domain.KindInterest {
		out.CategoryID = cat.ID
	}
	if out.Kind == domain.KindFee {
		out.CategoryID = feeCat.ID
	}
	if !in.Amount.Currency().IsZero() {
		g, err := r.Transfers().Insert(ctx, domain.TransferGroup{})
		if err != nil {
			return fmt.Errorf("create transfer: %w", err)
		}
		out.TransferGroupID, in.TransferGroupID = g.ID, g.ID
		leg, err := r.Transactions().Insert(ctx, in)
		if err != nil {
			return fmt.Errorf("create principal leg: %w", err)
		}
		if j != nil {
			j.Track(leg.ID)
			j.TrackGroup(g.ID)
		}
	}
	if err := r.Transactions().Update(ctx, out); err != nil {
		return fmt.Errorf("book installment: %w", err)
	}
	if p.Link != nil {
		if err := r.Loans().LinkInstallment(ctx, p.Link.LoanID, p.Link.ScheduleFrom, p.Link.Due, out.ID); err != nil {
			return fmt.Errorf("link installment: %w", err)
		}
	}
	for _, e := range []struct {
		tx  domain.Transaction
		cat domain.Category
	}{{exp, cat}, {fee, feeCat}} {
		if e.tx.Amount.Currency().IsZero() {
			continue
		}
		e.tx.CategoryID = e.cat.ID
		row, err := r.Transactions().Insert(ctx, e.tx)
		if err != nil {
			return fmt.Errorf("create %s expense: %w", e.tx.Kind, err)
		}
		if j != nil {
			j.Track(row.ID)
		}
	}
	return nil
}

// storeConfirmCategories returns the interest and fee categories of p, creating the ones its
// legs need that are not stored yet.
func storeConfirmCategories(ctx context.Context, r app.Repos, p ConfirmPlan) (interest, fee domain.Category, err error) {
	has := func(tx domain.Transaction) bool { return !tx.Amount.Currency().IsZero() }
	interest, err = ensureCategory(ctx, r, p.Category, p.Principal.Kind == domain.KindInterest || has(p.Expense))
	if err != nil {
		return domain.Category{}, domain.Category{}, err
	}
	fee, err = ensureCategory(ctx, r, p.FeeCategory, p.Principal.Kind == domain.KindFee || has(p.Fee))
	return interest, fee, err
}

// ensureCategory returns cat, creating it first when it is needed and not stored yet. It looks
// the name up again because an earlier plan of the same write may have created it.
func ensureCategory(ctx context.Context, r app.Repos, cat domain.Category, needed bool) (domain.Category, error) {
	if cat.ID != 0 || !needed {
		return cat, nil
	}
	found, err := expenseCategory(ctx, r, cat.Name)
	if err != nil || found.ID != 0 {
		return found, err
	}
	created, err := r.Categories().Insert(ctx, found)
	if err != nil {
		return domain.Category{}, fmt.Errorf("create category %q: %w", found.Name, err)
	}
	return created, nil
}
