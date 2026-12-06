package lending_test

import (
	"context"
	"errors"
	"testing"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/lending"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

func feeReq() lending.AddRequest {
	req := addReq()
	req.Fee = "4.00"
	return req
}

func TestAddProjectsInstallmentsWithFee(t *testing.T) {
	e := newEnv(t)
	e.add(t, feeReq())
	v, err := e.svc.Show(context.Background(), e.on, "Mortgage", "")
	if err != nil {
		t.Fatal(err)
	}
	first := v.Schedule.Installments[0]
	if first.Fees.Minor() != 400 {
		t.Fatalf("fees = %d, want 400 on every computed installment", first.Fees.Minor())
	}
	total, err := first.Total()
	if err != nil {
		t.Fatal(err)
	}
	recs := e.projections(t)
	if len(recs) != 1 {
		t.Fatalf("projections = %+v, want 1", recs)
	}
	rec := recs[0]
	if rec.Amount.Minor() != -total.Minor() || rec.AccountID != e.main.ID || rec.Start != date("2026-02-01") ||
		rec.End != date("2027-01-01") || rec.Rule.DayOfMonth != 1 || rec.Description != "Mortgage installment" {
		t.Fatalf("projection = %+v, want %d monthly from 2026-02-01 to 2027-01-01", rec, -total.Minor())
	}
}

func TestConfirmBooksFeesApart(t *testing.T) {
	e := newEnv(t)
	e.add(t, feeReq())
	e.generate(t, "2026-02-01")
	pend := e.pending(t)
	if len(pend) != 1 {
		t.Fatalf("pending = %d, want 1", len(pend))
	}
	p := e.confirm(t, pend[0])
	if len(p.Warnings) != 0 {
		t.Errorf("warnings = %v, want none: the fee is part of the scheduled total", p.Warnings)
	}
	if p.Fee.Amount.Minor() != -400 || p.Fee.Kind != domain.KindFee || p.Expense.Kind != domain.KindInterest {
		t.Fatalf("fee leg = %+v, interest leg = %+v", p.Fee, p.Expense)
	}
	var fees, interest domain.Category
	_ = e.store.Read(context.Background(), func(r app.Repos) error {
		cats, _ := r.Categories().List(context.Background())
		for _, c := range cats {
			switch c.Name {
			case lending.FeeCategory:
				fees = c
			case lending.InterestCategory:
				interest = c
			}
		}
		return nil
	})
	if fees.ID == 0 || interest.ID == 0 {
		t.Fatalf("categories: fees %+v, interest %+v", fees, interest)
	}
	// Confirming linked the projected occurrence to its installment.
	_ = e.store.Read(context.Background(), func(r app.Repos) error {
		ref, err := r.Loans().InstallmentOfTransaction(context.Background(), pend[0].ID)
		if err != nil || ref.Due != date("2026-02-01") {
			t.Errorf("installment of confirmed tx = %+v, %v", ref, err)
		}
		return nil
	})
}

func (e env) link(t tb, req lending.LinkRequest) (lending.LinkPlan, error) {
	t.Helper()
	ctx := context.Background()
	p, err := e.svc.PlanLink(ctx, e.on, req)
	if err != nil {
		return p, err
	}
	return p, e.svc.ApplyLink(ctx, p)
}

func (e env) payment(t tb, d string, minor int64) domain.Transaction {
	t.Helper()
	return e.insert(t, domain.Transaction{
		AccountID: e.main.ID, Date: date(d), Amount: money(minor), Status: domain.StatusBooked,
		Kind: domain.KindPayment, Description: "Rata",
	})
}

func TestLinkInstallments(t *testing.T) {
	e := newEnv(t)
	e.add(t, feeReq())
	e.generate(t, "2026-03-01") // projected pending on 02-01 and 03-01
	a := e.payment(t, "2026-02-03", -101_995)
	b := e.payment(t, "2026-02-27", -101_995)
	p, err := e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{a.ID, b.ID}})
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if len(p.Installments) != 2 || p.Installments[0].Due != date("2026-02-01") || p.Installments[1].Due != date("2026-03-01") {
		t.Fatalf("linked dues = %+v", p.Installments)
	}
	if len(p.Replaced) != 2 || len(e.pending(t)) != 0 {
		t.Fatalf("replaced = %v, pending left = %d; want both projected occurrences replaced", p.Replaced, len(e.pending(t)))
	}
	if tx := e.get(t, a.ID); tx.Kind != domain.KindTransfer || tx.TransferGroupID == 0 {
		t.Errorf("linked payment = %+v, want the principal transfer leg", tx)
	}
	// A linked payment cannot pay a second installment.
	if _, err := e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{a.ID}}); err == nil {
		t.Error("linked a payment twice")
	}
	// After the last due no installment is within the automatic window: --due names it.
	c := e.payment(t, "2027-03-01", -50_000)
	if _, err := e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{c.ID}}); err == nil {
		t.Error("matched an installment outside the window")
	}
	p, err = e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{c.ID}, Due: "2026-07-01"})
	if err != nil || p.Installments[0].Due != date("2026-07-01") || len(p.Installments[0].Warnings) != 1 {
		t.Fatalf("link --due = %+v, %v", p.Installments, err)
	}
}

func TestLinkRejects(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	income := e.payment(t, "2026-02-01", 5000)
	reconciled := e.insert(t, domain.Transaction{
		AccountID: e.main.ID, Date: date("2026-02-01"), Amount: money(-5000), Status: domain.StatusReconciled,
		Kind: domain.KindPayment, Description: "x",
	})
	pay := e.payment(t, "2026-02-01", -5000)
	for name, req := range map[string]lending.LinkRequest{
		"no transaction":     {Loan: "Mort"},
		"income":             {Loan: "Mort", TxIDs: []domain.TransactionID{income.ID}},
		"reconciled":         {Loan: "Mort", TxIDs: []domain.TransactionID{reconciled.ID}},
		"due with two":       {Loan: "Mort", TxIDs: []domain.TransactionID{pay.ID, pay.ID}, Due: "2026-02-01"},
		"mode alone":         {Loan: "Mort", TxIDs: []domain.TransactionID{pay.ID}, Mode: "reduce_term"},
		"prepayment no mode": {Loan: "Mort", TxIDs: []domain.TransactionID{pay.ID}, Prepayment: true},
		"bad mode":           {Loan: "Mort", TxIDs: []domain.TransactionID{pay.ID}, Prepayment: true, Mode: "x"},
		"unknown loan":       {Loan: "Nope", TxIDs: []domain.TransactionID{pay.ID}},
	} {
		if _, err := e.svc.PlanLink(context.Background(), e.on, req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLinkPrepaymentRestartsProjection(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	before := e.projections(t)[0]
	e.generate(t, "2026-03-01")
	pre := e.payment(t, "2026-02-10", -300_000)
	p, err := e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{pre.ID}, Prepayment: true, Mode: "reduce_installment"})
	if err != nil {
		t.Fatalf("link --prepayment: %v", err)
	}
	if p.Prepayment == nil || p.Prepayment.Event.Event.EventDate != date("2026-02-10") {
		t.Fatalf("prepayment plan = %+v", p.Prepayment)
	}
	if tx := e.get(t, pre.ID); tx.Kind != domain.KindTransfer || tx.TransferGroupID == 0 {
		t.Errorf("prepayment = %+v, want a transfer to the loan", tx)
	}
	v, err := e.svc.Show(context.Background(), e.on, "Mortgage", "2026-02-10")
	if err != nil || len(v.Events) != 1 || v.Events[0].Kind != domain.EventKindPrepayment {
		t.Fatalf("events = %+v, %v", v.Events, err)
	}
	recs := e.projections(t)
	if len(recs) != 2 {
		t.Fatalf("projections = %+v, want the old one ended and a new one", recs)
	}
	old, cur := recs[0], recs[1]
	if old.End != date("2026-02-09") || cur.Start != date("2026-03-01") || -cur.Amount.Minor() >= -before.Amount.Minor() {
		t.Fatalf("old = %+v, new = %+v; want the old ended on 2026-02-09 and a lower installment from 2026-03-01", old, cur)
	}
	// The pending occurrence due after the prepayment was replaced by the new projection's.
	for _, tx := range e.pending(t) {
		if tx.Date == date("2026-03-01") && tx.RecurrenceID != domain.RecurrenceID(cur.ID) {
			t.Errorf("stale pending installment %+v", tx)
		}
	}
	// The prepayment cannot be undone: undo stops at its barrier.
	if _, err := e.link(t, lending.LinkRequest{Loan: "Mort", TxIDs: []domain.TransactionID{pre.ID}, Prepayment: true, Mode: "reduce_term"}); err == nil {
		t.Error("the same payment prepaid twice")
	}
}

func TestRecurringModuleRespectsProjection(t *testing.T) {
	e := newEnv(t)
	e.add(t, addReq())
	rec := e.projections(t)[0]
	noLoans := must(module.Validate([]module.ID{module.Core, module.Recurring}))
	e.on = noLoans
	if n := e.generate(t, "2026-06-01"); n != 0 {
		t.Errorf("generated %d occurrences of a loan projection with the loans module off", n)
	}
	err := e.store.Read(context.Background(), func(r app.Repos) error {
		got, err := r.Recurrences().Get(context.Background(), rec.ID)
		if err != nil || got.LoanID == 0 {
			t.Errorf("projection = %+v, %v", got, err)
		}
		return nil
	})
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
}
