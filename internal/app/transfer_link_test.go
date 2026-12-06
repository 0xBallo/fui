package app_test

import (
	"testing"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
)

func TestLinkTransfer(t *testing.T) {
	tests := []struct {
		name    string
		a, b    [2]string // account, amount
		swap    bool
		wantErr *domain.Error
		wantFee int64
	}{
		{name: "same amount", a: [2]string{"Fineco", "-500"}, b: [2]string{"Risparmio", "500"}},
		{name: "order does not matter", a: [2]string{"Fineco", "-500"}, b: [2]string{"Risparmio", "500"}, swap: true},
		{name: "outflow larger than inflow is a fee", a: [2]string{"Fineco", "-501.5"}, b: [2]string{"Risparmio", "500"}, wantFee: 150},
		{name: "cross currency", a: [2]string{"Fineco", "-100"}, b: [2]string{"Dollars", "108"}},
		{name: "same account", a: [2]string{"Fineco", "-5"}, b: [2]string{"Fineco", "5"}, wantErr: domain.ErrInvalidValue},
		{name: "two outflows", a: [2]string{"Fineco", "-5"}, b: [2]string{"Risparmio", "-5"}, wantErr: domain.ErrInvalidValue},
		{name: "inflow larger than outflow", a: [2]string{"Fineco", "-5"}, b: [2]string{"Risparmio", "6"}, wantErr: domain.ErrInvalidValue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := transferEnv(t)
			ctx := t.Context()
			a := e.tx(t, app.AddTxRequest{Account: tt.a[0], Amount: tt.a[1], Description: "a"})
			b := e.tx(t, app.AddTxRequest{Account: tt.b[0], Amount: tt.b[1], Description: "b"})
			req := app.LinkTransferRequest{A: a.ID, B: b.ID}
			if tt.swap {
				req = app.LinkTransferRequest{A: b.ID, B: a.ID}
			}
			p, err := e.svc.PlanLinkTransfer(ctx, req)
			if tt.wantErr != nil {
				wantCode(t, err, tt.wantErr)
				return
			}
			wantNoErr(t, err)
			res, err := e.svc.ApplyLinkTransfer(ctx, p)
			wantNoErr(t, err)
			if res.Out.ID != a.ID || res.In.ID != b.ID {
				t.Errorf("legs = %d / %d, want %d / %d", res.Out.ID, res.In.ID, a.ID, b.ID)
			}
			v, err := e.svc.ShowTx(ctx, b.ID)
			wantNoErr(t, err)
			if v.Transaction.Kind != domain.KindTransfer || v.Transfer == nil || v.Transfer.Out.TransactionID != a.ID || v.Transfer.Fee.Minor() != tt.wantFee {
				t.Errorf("in leg after link = %+v", v)
			}
		})
	}
}

func TestLinkTransferRefusesLinkedOrMissing(t *testing.T) {
	e := transferEnv(t)
	ctx := t.Context()
	a := e.tx(t, app.AddTxRequest{Account: "Fineco", Amount: "-5", Description: "a"})
	b := e.tx(t, app.AddTxRequest{Account: "Risparmio", Amount: "5", Description: "b"})
	_, err := e.svc.PlanLinkTransfer(ctx, app.LinkTransferRequest{A: a.ID, B: a.ID})
	wantCode(t, err, domain.ErrInvalidValue)
	_, err = e.svc.PlanLinkTransfer(ctx, app.LinkTransferRequest{A: a.ID, B: 9999})
	wantCode(t, err, domain.ErrNotFound)

	p, err := e.svc.PlanLinkTransfer(ctx, app.LinkTransferRequest{A: a.ID, B: b.ID})
	wantNoErr(t, err)
	_, err = e.svc.ApplyLinkTransfer(ctx, p)
	wantNoErr(t, err)
	_, err = e.svc.PlanLinkTransfer(ctx, app.LinkTransferRequest{A: a.ID, B: b.ID})
	wantCode(t, err, domain.ErrInvalidValue)
	_, err = e.svc.ApplyLinkTransfer(ctx, p) // a stale plan must not link twice
	wantCode(t, err, domain.ErrInvalidValue)
}

func TestUndoLinkTransfer(t *testing.T) {
	e := transferEnv(t)
	ctx := t.Context()
	a := e.tx(t, app.AddTxRequest{Account: "Fineco", Amount: "-5", Description: "a"})
	b := e.tx(t, app.AddTxRequest{Account: "Risparmio", Amount: "5", Description: "b"})
	p, err := e.svc.PlanLinkTransfer(ctx, app.LinkTransferRequest{A: a.ID, B: b.ID})
	wantNoErr(t, err)
	_, err = e.svc.ApplyLinkTransfer(ctx, p)
	wantNoErr(t, err)

	up, err := e.svc.PlanUndo(ctx)
	wantNoErr(t, err)
	wantNoErr(t, e.svc.ApplyUndo(ctx, up))
	for _, id := range []domain.TransactionID{a.ID, b.ID} {
		v, err := e.svc.ShowTx(ctx, id)
		wantNoErr(t, err)
		if v.Transaction.Kind != domain.KindPayment || v.Transfer != nil {
			t.Errorf("transaction %d after undo = kind %q, transfer %+v; want an unlinked payment", id, v.Transaction.Kind, v.Transfer)
		}
	}
}
