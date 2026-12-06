package lending

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// LinkRequest links existing payments, imported or typed, to loan Loan. Without Prepayment each
// transaction pays one installment: the one due on Due when set (one transaction only), else the
// unpaid one due closest to its date, within 15 days. With Prepayment the single transaction is a
// partial prepayment on its date, and Mode (reduce_installment or reduce_term) says how the
// schedule adapts.
type LinkRequest struct {
	Loan       string
	TxIDs      []domain.TransactionID
	Due        string
	Prepayment bool
	Mode       string
}

// LinkPlan is the plan to book Installments, delete the Replaced pending transactions the loan
// projection created for the same installments, or book Prepayment.
type LinkPlan struct {
	app.Plan
	Installments []ConfirmPlan
	Replaced     []domain.TransactionID
	Prepayment   *PrepaymentPlan
}

// PrepaymentPlan books a partial prepayment: Out is the payment turned into a transfer to the
// liability account, In its other leg, and Event the schedule version the prepayment produces.
type PrepaymentPlan struct {
	Out   domain.Transaction
	In    domain.Transaction
	Event EventPlan
}

// PlanLink plans linking the payments of req to the loan, without writing.
func (s *Service) PlanLink(ctx context.Context, enabled module.Set, req LinkRequest) (LinkPlan, error) {
	if err := require(enabled); err != nil {
		return LinkPlan{}, err
	}
	if err := validateLink(req); err != nil {
		return LinkPlan{}, err
	}
	var due domain.Date
	if req.Due != "" {
		var err error
		if due, err = s.date(req.Due); err != nil {
			return LinkPlan{}, err
		}
	}
	today, err := s.today()
	if err != nil {
		return LinkPlan{}, err
	}
	var out LinkPlan
	err = s.store.Read(ctx, func(r app.Repos) error {
		infos, err := loanInfos(ctx, r)
		if err != nil {
			return err
		}
		info, err := pickLoan(infos, req.Loan)
		if err != nil {
			return err
		}
		txs := make([]domain.Transaction, 0, len(req.TxIDs))
		for _, id := range req.TxIDs {
			tx, err := linkable(ctx, r, id)
			if err != nil {
				return err
			}
			txs = append(txs, tx)
		}
		if req.Prepayment {
			out, err = s.planPrepayment(ctx, r, info, txs[0], req.Mode, today)
			return err
		}
		out, err = planInstallmentLinks(ctx, r, info, txs, due)
		return err
	})
	return out, err
}

// validateLink checks the flags of req fit together.
func validateLink(req LinkRequest) error {
	switch {
	case len(req.TxIDs) == 0:
		return &domain.Error{
			Code: domain.CodeMissingField, Message: "at least one transaction is required",
			Details: map[string]any{"field": "id"},
		}
	case (req.Prepayment || req.Due != "") && len(req.TxIDs) > 1:
		return invalid("id", "--due and --prepayment take a single transaction")
	case req.Prepayment != (req.Mode != ""):
		return invalid("mode", "--mode is required with --prepayment, and only with it")
	case req.Prepayment && req.Due != "":
		return invalid("due", "--due does not apply to a prepayment")
	}
	return nil
}

// linkable returns transaction id when it can pay a loan: a payment not yet split into a
// transfer, not reconciled and not linked to an installment already.
func linkable(ctx context.Context, r app.Repos, id domain.TransactionID) (domain.Transaction, error) {
	tx, err := r.Transactions().Get(ctx, id)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get transaction %d: %w", id, err)
	}
	switch {
	case tx.Amount.Sign() >= 0:
		return domain.Transaction{}, invalid("id", fmt.Sprintf("transaction %d is not a payment", id))
	case tx.Status == domain.StatusReconciled:
		return domain.Transaction{}, invalid("id", fmt.Sprintf("transaction %d is reconciled", id))
	case tx.TransferGroupID != 0:
		return domain.Transaction{}, invalid("id", fmt.Sprintf("transaction %d is already a transfer", id))
	}
	_, err = r.Loans().InstallmentOfTransaction(ctx, id)
	switch {
	case err == nil:
		return domain.Transaction{}, invalid("id", fmt.Sprintf("transaction %d already pays an installment", id))
	case !errors.Is(err, domain.ErrNotFound):
		return domain.Transaction{}, fmt.Errorf("installment of transaction %d: %w", id, err)
	}
	return tx, nil
}

// planInstallmentLinks matches every payment of txs to an installment of info and splits it;
// the pending transactions the projection created for those installments are replaced.
func planInstallmentLinks(ctx context.Context, r app.Repos, info Info, txs []domain.Transaction, due domain.Date) (LinkPlan, error) {
	cats, err := loadConfirmCategories(ctx, r)
	if err != nil {
		return LinkPlan{}, err
	}
	projected, err := projectedPending(ctx, r, info.Loan.ID)
	if err != nil {
		return LinkPlan{}, err
	}
	linking := map[domain.TransactionID]bool{}
	for _, tx := range txs {
		linking[tx.ID] = true
	}
	var out LinkPlan
	claimed := map[domain.Date]bool{}
	for _, tx := range txs {
		s, err := pickInstallment(ctx, r, info.Loan, tx.Date, due, claimed)
		if err != nil {
			return LinkPlan{}, fmt.Errorf("transaction %d: %w", tx.ID, err)
		}
		claimed[s.Inst.Due] = true
		p, err := buildConfirm(info, tx, s, cats)
		if err != nil {
			return LinkPlan{}, err
		}
		p.Link = &app.InstallmentRef{LoanID: info.Loan.ID, ScheduleFrom: s.From, Due: s.Inst.Due}
		out.Installments = append(out.Installments, p)
		out.Changes = append(out.Changes, p.Changes...)
		for _, pt := range projected {
			if dueOf(pt) == s.Inst.Due && !linking[pt.ID] {
				out.Replaced = append(out.Replaced, pt.ID)
				out.Changes = append(out.Changes, app.Change{
					Op: app.OpDelete, Entity: app.EntityTransaction, Fields: map[string]any{"id": int64(pt.ID)},
					Summary: fmt.Sprintf("delete projected installment %d due %s, paid by transaction %d", pt.ID, s.Inst.Due, tx.ID),
				})
			}
		}
	}
	out.Bulk = len(out.Installments) > 1
	return out, nil
}

// projectedPending returns the pending transactions the projections of loanID created.
func projectedPending(ctx context.Context, r app.Repos, loanID domain.LoanID) ([]domain.Transaction, error) {
	recs, err := projections(ctx, r, loanID)
	if err != nil {
		return nil, err
	}
	var out []domain.Transaction
	for _, rec := range recs {
		pending, err := r.Recurrences().PendingOf(ctx, rec.ID)
		if err != nil {
			return nil, fmt.Errorf("pending of recurrence %d: %w", rec.ID, err)
		}
		out = append(out, pending...)
	}
	return out, nil
}

// planPrepayment turns tx into a transfer to the liability account of info and plans the
// prepayment event of its amount on its date.
func (s *Service) planPrepayment(ctx context.Context, r app.Repos, info Info, tx domain.Transaction, mode string, today domain.Date) (LinkPlan, error) {
	if tx.Status == domain.StatusPending {
		return LinkPlan{}, invalid("id", fmt.Sprintf("transaction %d is pending: a prepayment must be booked", tx.ID))
	}
	if tx.Amount.Currency() != info.Loan.Principal.Currency() {
		return LinkPlan{}, invalid("id", fmt.Sprintf("transaction %d is not in the loan currency", tx.ID))
	}
	m := domain.PrepaymentMode(strings.ToLower(strings.TrimSpace(mode)))
	if !m.Valid() {
		return LinkPlan{}, invalid("mode", fmt.Sprintf("unknown prepayment mode %q", mode))
	}
	prepaid, err := tx.Amount.Neg()
	if err != nil {
		return LinkPlan{}, err
	}
	ev := domain.LoanEvent{
		LoanID: info.Loan.ID, Kind: domain.EventKindPrepayment, EventDate: tx.Date, PrepaidAmount: &prepaid, PrepayMode: &m,
	}
	evPlan, err := planEvent(ctx, r, info.Loan, ev, today)
	if err != nil {
		return LinkPlan{}, err
	}
	out := tx
	out.Kind, out.CategoryID = domain.KindTransfer, 0
	in := domain.Transaction{
		AccountID: info.Account.ID, Date: tx.Date, Amount: prepaid, Status: domain.StatusBooked,
		Kind: domain.KindTransfer, Description: info.Loan.Name + " prepayment",
	}
	plan := LinkPlan{Prepayment: &PrepaymentPlan{Out: out, In: in, Event: evPlan}}
	plan.Changes = append([]app.Change{{
		Op: app.OpCreate, Entity: app.EntityTransfer,
		Summary: fmt.Sprintf("turn transaction %d into a prepayment of %s to loan %q", tx.ID, prepaid, info.Loan.Name),
		Fields:  map[string]any{"id": int64(tx.ID), "to": info.Loan.Name, "amount": prepaid.Minor(), "amount_currency": prepaid.Currency().Code()},
	}}, evPlan.Changes...)
	return plan, nil
}

// ApplyLink books the plan: each installment payment is split and linked (journaled, so undo
// reverts the last one), the projected pending transactions it replaces are deleted; a
// prepayment becomes a transfer to the loan and stores its schedule version, and cannot be undone.
func (s *Service) ApplyLink(ctx context.Context, p LinkPlan) error {
	return s.write(ctx, p.Bulk, func(r app.Repos) error {
		for _, id := range p.Replaced {
			if err := r.Transactions().Delete(ctx, id); err != nil {
				return fmt.Errorf("delete projected installment %d: %w", id, err)
			}
		}
		for _, c := range p.Installments {
			if err := applyConfirm(ctx, r, c, s.clock); err != nil {
				return err
			}
		}
		if p.Prepayment == nil {
			return nil
		}
		if err := storePrepayment(ctx, r, *p.Prepayment); err != nil {
			return err
		}
		// The schedule version cannot be undone, so the transfer is not journaled either.
		return app.JournalBarrier(ctx, r, s.clock, "loan prepayment")
	})
}

func storePrepayment(ctx context.Context, r app.Repos, p PrepaymentPlan) error {
	g, err := r.Transfers().Insert(ctx, domain.TransferGroup{})
	if err != nil {
		return fmt.Errorf("create transfer: %w", err)
	}
	out, in := p.Out, p.In
	out.TransferGroupID, in.TransferGroupID = g.ID, g.ID
	if _, err := r.Transactions().Insert(ctx, in); err != nil {
		return fmt.Errorf("create prepayment leg: %w", err)
	}
	if err := r.Transactions().Update(ctx, out); err != nil {
		return fmt.Errorf("book prepayment: %w", err)
	}
	return applyEvent(ctx, r, p.Event)
}
