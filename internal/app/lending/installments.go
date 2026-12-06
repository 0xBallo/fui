package lending

import (
	"context"
	"fmt"
	"strings"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// InterestCategory is the dedicated expense category of installment interest.
const InterestCategory = "Loan interest"

// FeeCategory is the dedicated expense category of installment collection fees, which repay
// neither principal nor interest.
const FeeCategory = "Loan fees"

// installmentDescription is the description of the pending transaction of a loan installment.
func installmentDescription(name string) string { return name + " installment" }

// ConfirmPlan is the plan to book an installment payment as a principal transfer to the loan's
// liability account plus, when there is any, an interest expense and a fee expense.
//
// When the amount actually debited differs from the schedule, Warnings says so and
// ProposedRate is the annual rate that would make the scheduled installment match it; the rate
// is only proposed, never applied (record a rate_change event to adopt it).
type ConfirmPlan struct {
	app.Plan
	Loan         Info
	Principal    domain.Transaction // the original transaction, turned into the transfer out leg
	In           domain.Transaction // transfer in leg on the liability account; zero when no principal
	Expense      domain.Transaction // interest; zero when none
	Fee          domain.Transaction // collection fees; zero when none
	Category     domain.Category    // interest category, ID zero until created on apply
	FeeCategory  domain.Category    // fee category, ID zero until created on apply
	Warnings     []string
	ProposedRate domain.AnnualRate // zero when no proposal
	Due          domain.Date       // due date of the installment the payment pays
	// Link is the installment the payment is linked to on apply; nil when it is linked already.
	Link *app.InstallmentRef
}

// PlanConfirm splits the pending installment transaction txID (one a loan projection created,
// or one linked to an installment) into principal, interest and fees, following the schedule
// version in force at its due date.
func (s *Service) PlanConfirm(ctx context.Context, enabled module.Set, txID domain.TransactionID) (ConfirmPlan, error) {
	if err := require(enabled); err != nil {
		return ConfirmPlan{}, err
	}
	var out ConfirmPlan
	err := s.store.Read(ctx, func(r app.Repos) error {
		tx, err := r.Transactions().Get(ctx, txID)
		if err != nil {
			return fmt.Errorf("get transaction %d: %w", txID, err)
		}
		if tx.Status != domain.StatusPending || tx.Amount.Sign() >= 0 {
			return invalid("status", "transaction is not a pending payment")
		}
		out, err = planConfirmTx(ctx, r, tx)
		return err
	})
	return out, err
}

// expenseCategory returns the category called name, or a new expense category to create.
func expenseCategory(ctx context.Context, r app.Repos, name string) (domain.Category, error) {
	cats, err := r.Categories().List(ctx)
	if err != nil {
		return domain.Category{}, fmt.Errorf("list categories: %w", err)
	}
	for _, c := range cats {
		if strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return domain.NewCategory(name, domain.CategoryExpense)
}

// confirmCategories are the expense categories of the interest and fee legs.
type confirmCategories struct{ interest, fee domain.Category }

func loadConfirmCategories(ctx context.Context, r app.Repos) (confirmCategories, error) {
	interest, err := expenseCategory(ctx, r, InterestCategory)
	if err != nil {
		return confirmCategories{}, err
	}
	fee, err := expenseCategory(ctx, r, FeeCategory)
	return confirmCategories{interest: interest, fee: fee}, err
}

// buildConfirm splits the payment tx of s: the scheduled principal (at most what was debited)
// becomes a transfer to the liability account, the scheduled fees (at most what is left) a fee
// expense, and the rest the interest, so a payment that differs from the schedule changes the
// interest only.
func buildConfirm(info Info, tx domain.Transaction, s scheduled, cats confirmCategories) (ConfirmPlan, error) {
	cur := tx.Amount.Currency()
	actual := -tx.Amount.Minor()
	principal := min(s.Inst.Principal.Minor(), actual)
	fees := min(s.Inst.Fees.Minor(), actual-principal)
	interest := actual - principal - fees
	p := ConfirmPlan{Loan: info, Category: cats.interest, FeeCategory: cats.fee, Due: s.Inst.Due}
	warn, err := mismatch(tx.Amount, s.Inst)
	if err != nil {
		return ConfirmPlan{}, err
	}
	if warn != "" {
		p.Warnings = append(p.Warnings, warn)
		p.ProposedRate = proposeRate(info.Loan, s.Inst, s.Rate, s.Left, actual)
	}
	money := func(minor int64) (domain.Money, error) { return domain.NewMoney(minor, cur) }
	tx.Status = domain.StatusBooked
	if p.Expense, err = expenseLeg(info, tx, interest, domain.KindInterest, cats.interest); err != nil {
		return ConfirmPlan{}, err
	}
	if p.Fee, err = expenseLeg(info, tx, fees, domain.KindFee, cats.fee); err != nil {
		return ConfirmPlan{}, err
	}
	switch {
	case principal > 0:
		out, err := money(-principal)
		if err != nil {
			return ConfirmPlan{}, err
		}
		in, err := money(principal)
		if err != nil {
			return ConfirmPlan{}, err
		}
		tx.Amount, tx.Kind, tx.CategoryID = out, domain.KindTransfer, 0
		p.In = domain.Transaction{
			AccountID: info.Account.ID, Date: tx.Date, Amount: in, Status: domain.StatusBooked,
			Kind: domain.KindTransfer, Description: info.Loan.Name + " principal",
		}
	case interest > 0:
		// No principal: the original transaction itself is the interest expense.
		tx.Amount, tx.Kind, tx.CategoryID = p.Expense.Amount, domain.KindInterest, cats.interest.ID
		p.Expense = domain.Transaction{}
	default:
		// Fees only: the original transaction itself is the fee expense.
		tx.Amount, tx.Kind, tx.CategoryID = p.Fee.Amount, domain.KindFee, cats.fee.ID
		p.Fee = domain.Transaction{}
	}
	p.Principal = tx
	p.Changes = confirmChanges(p)
	return p, nil
}

// expenseLeg is the expense of minor (positive) that payment tx books in cat, or the zero
// transaction when minor is zero.
func expenseLeg(info Info, tx domain.Transaction, minor int64, kind domain.TxKind, cat domain.Category) (domain.Transaction, error) {
	if minor <= 0 {
		return domain.Transaction{}, nil
	}
	m, err := domain.NewMoney(-minor, tx.Amount.Currency())
	desc := info.Loan.Name + " interest"
	if kind == domain.KindFee {
		desc = info.Loan.Name + " fees"
	}
	return domain.Transaction{
		AccountID: tx.AccountID, Date: tx.Date, DueDate: tx.DueDate, Status: domain.StatusBooked,
		Kind: kind, CategoryID: cat.ID, Description: desc, Amount: m,
	}, err
}

// confirmChanges lists what applying p does, for rendering.
func confirmChanges(p ConfirmPlan) []app.Change {
	cur := p.Principal.Amount.Currency().Code()
	ch := []app.Change{{
		Op: app.OpUpdate, Entity: app.EntityTransaction,
		Summary: fmt.Sprintf("confirm installment %d of loan %q due %s", p.Principal.ID, p.Loan.Loan.Name, p.Due),
		Fields:  map[string]any{"id": int64(p.Principal.ID), "status": string(domain.StatusBooked)},
	}}
	if !p.In.Amount.Currency().IsZero() {
		ch = append(ch, app.Change{
			Op: app.OpCreate, Entity: app.EntityTransfer,
			Summary: fmt.Sprintf("transfer %s to loan %q", p.In.Amount, p.Loan.Loan.Name),
			Fields:  map[string]any{"to": p.Loan.Loan.Name, "amount": p.In.Amount.Minor(), "amount_currency": cur},
		})
	}
	if !p.Expense.Amount.Currency().IsZero() {
		ch = append(ch, app.Change{
			Op: app.OpCreate, Entity: app.EntityTransaction,
			Summary: fmt.Sprintf("book interest %s in %q", p.Expense.Amount, p.Category.Name),
			Fields:  map[string]any{"amount": p.Expense.Amount.Minor(), "amount_currency": cur},
		})
	}
	if !p.Fee.Amount.Currency().IsZero() {
		ch = append(ch, app.Change{
			Op: app.OpCreate, Entity: app.EntityTransaction,
			Summary: fmt.Sprintf("book fees %s in %q", p.Fee.Amount, p.FeeCategory.Name),
			Fields:  map[string]any{"amount": p.Fee.Amount.Minor(), "amount_currency": cur},
		})
	}
	return ch
}

// mismatch describes how the debited amount differs from the scheduled installment, "" if equal.
func mismatch(debited domain.Money, inst domain.Installment) (string, error) {
	scheduled, err := inst.Total()
	if err != nil {
		return "", err
	}
	if scheduled.Minor() == -debited.Minor() {
		return "", nil
	}
	return fmt.Sprintf("debited %s but the schedule expects %s", debited, scheduled), nil
}

// proposeRate finds the annual rate (basis points) whose first computed payment over the capital
// still owed before inst equals actual, or the closest one; 0 when no candidate exists. It
// is a proposal only.
func proposeRate(loan domain.Loan, inst domain.Installment, current domain.AnnualRate, termLeft int, actual int64) domain.AnnualRate {
	capital := inst.Remaining.Minor() + inst.Principal.Minor()
	if capital <= 0 {
		return 0
	}
	synth := loan
	m, err := domain.NewMoney(capital, loan.Principal.Currency())
	if err != nil {
		return 0
	}
	synth.Principal = m
	from, err := inst.Due.AddMonths(-1)
	if err != nil {
		return 0
	}
	term := termLeft
	first := func(bp int64) (int64, bool) {
		sch, err := domain.ComputeSchedule(synth, from, domain.AnnualRate(bp), term, 0)
		if err != nil || len(sch.Installments) == 0 {
			return 0, false
		}
		t, err := sch.Installments[0].Total()
		return t.Minor(), err == nil
	}
	lo, hi := int64(1), int64(5000)
	for lo < hi {
		mid := (lo + hi) / 2
		if v, ok := first(mid); !ok || v < actual {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if domain.AnnualRate(lo) == current {
		return 0
	}
	return domain.AnnualRate(lo)
}

// ApplyConfirm books the transaction of the plan: it turns it into the principal transfer leg
// (or the interest expense when the installment has no principal), stores the matching leg on
// the liability account and the interest and fees expense, creating the category when missing.
func (s *Service) ApplyConfirm(ctx context.Context, p ConfirmPlan) error {
	return s.write(ctx, false, func(r app.Repos) error { return applyConfirm(ctx, r, p, s.clock) })
}

// CatchUp gives every loan without one the recurrence that projects its installments from today
// on, so a loan created by an import, or before projections existed, gets one too; the recurring
// module then creates their pending transactions. It is a no-op while the loans module is disabled
// and idempotent. It creates no transaction itself, so it returns 0.
func (s *Service) CatchUp(ctx context.Context, enabled module.Set, today domain.Date) (int, error) {
	if !enabled.Has(module.Loans) {
		return 0, nil
	}
	var missing []domain.Loan
	err := s.store.Read(ctx, func(r app.Repos) error {
		loans, err := r.Loans().List(ctx)
		if err != nil {
			return fmt.Errorf("list loans: %w", err)
		}
		for _, loan := range loans {
			recs, err := projections(ctx, r, loan.ID)
			if err != nil {
				return err
			}
			if len(recs) == 0 {
				missing = append(missing, loan)
			}
		}
		return nil
	})
	if err != nil || len(missing) == 0 {
		return 0, err
	}
	return 0, s.write(ctx, false, func(r app.Repos) error {
		for _, loan := range missing {
			if err := insertProjection(ctx, r, loan, today); err != nil {
				return err
			}
		}
		return nil
	})
}
