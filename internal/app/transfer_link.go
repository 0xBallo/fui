package app

import (
	"context"
	"fmt"

	"github.com/0xballo/fui/internal/domain"
)

// LinkTransferRequest links two transactions already in the archive as the two legs of a transfer.
// The order of the IDs does not matter: the outflow becomes the source leg.
type LinkTransferRequest struct {
	A domain.TransactionID
	B domain.TransactionID
}

// LinkTransferPlan is the plan to create the group and relabel both movements as its legs.
type LinkTransferPlan struct {
	Plan
	Group domain.TransferGroup
	Out   domain.Transaction
	In    domain.Transaction
}

// PlanLinkTransfer checks that the two movements can be the legs of one transfer without writing.
func (s *Service) PlanLinkTransfer(ctx context.Context, req LinkTransferRequest) (LinkTransferPlan, error) {
	var out LinkTransferPlan
	err := s.store.Read(ctx, func(r Repos) error {
		var err error
		out, err = buildLink(ctx, r, req)
		return err
	})
	return out, err
}

func buildLink(ctx context.Context, r Repos, req LinkTransferRequest) (LinkTransferPlan, error) {
	if req.A == req.B {
		return LinkTransferPlan{}, newError(domain.ErrInvalidValue, map[string]any{"field": "id"},
			"a transfer needs two different transactions")
	}
	a, err := r.Transactions().Get(ctx, req.A)
	if err != nil {
		return LinkTransferPlan{}, fmt.Errorf("get transaction %d: %w", req.A, err)
	}
	b, err := r.Transactions().Get(ctx, req.B)
	if err != nil {
		return LinkTransferPlan{}, fmt.Errorf("get transaction %d: %w", req.B, err)
	}
	for _, t := range []domain.Transaction{a, b} {
		if t.TransferGroupID != 0 {
			return LinkTransferPlan{}, newError(domain.ErrInvalidValue, map[string]any{"field": "id", "id": int64(t.ID)},
				"transaction %d is already part of a transfer", t.ID)
		}
	}
	outTx, inTx := a, b
	if a.Amount.Sign() > 0 {
		outTx, inTx = b, a
	}
	group, err := transferGroupOf(outTx, inTx)
	if err != nil {
		return LinkTransferPlan{}, err
	}
	outTx.Kind, inTx.Kind = domain.KindTransfer, domain.KindTransfer
	accts, err := r.Accounts().List(ctx)
	if err != nil {
		return LinkTransferPlan{}, fmt.Errorf("list accounts: %w", err)
	}
	names := map[domain.AccountID]string{}
	for _, ac := range accts {
		names[ac.ID] = ac.Name
	}
	f := map[string]any{"out_id": int64(outTx.ID), "in_id": int64(inTx.ID)}
	moneyFields(f, "out_amount", outTx.Amount)
	moneyFields(f, "in_amount", inTx.Amount)
	summary := fmt.Sprintf("link transactions %d and %d as a transfer of %s from %q to %q",
		outTx.ID, inTx.ID, inTx.Amount, names[outTx.AccountID], names[inTx.AccountID])
	ch := Change{Op: OpCreate, Entity: EntityTransfer, Summary: summary, Fields: f}
	return LinkTransferPlan{Plan: Plan{Changes: []Change{ch}}, Group: group, Out: outTx, In: inTx}, nil
}

// transferGroupOf builds the group of two legs; between accounts of one currency the part of the
// outflow the inflow does not cover is the transfer fee.
func transferGroupOf(out, in domain.Transaction) (domain.TransferGroup, error) {
	g := domain.TransferGroup{
		Out: domain.TransferLeg{TransactionID: out.ID, AccountID: out.AccountID, Amount: out.Amount},
		In:  domain.TransferLeg{TransactionID: in.ID, AccountID: in.AccountID, Amount: in.Amount},
	}
	if out.Amount.Currency() == in.Amount.Currency() {
		sum, err := out.Amount.Add(in.Amount)
		if err != nil {
			return domain.TransferGroup{}, fmt.Errorf("transfer legs: %w", err)
		}
		if sum.Sign() < 0 {
			if g.Fee, err = sum.Neg(); err != nil {
				return domain.TransferGroup{}, fmt.Errorf("transfer fee: %w", err)
			}
		}
	}
	g, err := domain.NewTransferGroup(g)
	if err != nil {
		return domain.TransferGroup{}, fmt.Errorf("transfer: %w", err)
	}
	return g, nil
}

// ApplyLinkTransfer creates the group and relabels both movements in one transaction. The plan is
// checked again against the archive, which may have changed since it was made.
func (s *Service) ApplyLinkTransfer(ctx context.Context, p LinkTransferPlan) (TransferResult, error) {
	var res TransferResult
	err := s.apply(ctx, p.Bulk, func(r Repos) error {
		fresh, err := buildLink(ctx, r, LinkTransferRequest{A: p.Out.ID, B: p.In.ID})
		if err != nil {
			return err
		}
		j, err := BeginJournal(ctx, r, fresh.Out.ID, fresh.In.ID)
		if err != nil {
			return err
		}
		g, err := r.Transfers().Insert(ctx, fresh.Group)
		if err != nil {
			return fmt.Errorf("create transfer: %w", err)
		}
		fresh.Out.TransferGroupID, fresh.In.TransferGroupID = g.ID, g.ID
		for _, t := range []domain.Transaction{fresh.Out, fresh.In} {
			if err := r.Transactions().Update(ctx, t); err != nil {
				return fmt.Errorf("link transaction %d: %w", t.ID, err)
			}
		}
		j.TrackGroup(g.ID)
		g.Out.TransactionID, g.In.TransactionID = fresh.Out.ID, fresh.In.ID
		res = TransferResult{Group: g, Out: fresh.Out, In: fresh.In}
		return j.Commit(ctx, r, s.clock, OpKindTxLink)
	})
	return res, err
}
