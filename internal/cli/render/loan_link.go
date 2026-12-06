package render

import (
	"fmt"
	"io"

	"github.com/0xballo/fui/internal/app/lending"
	"github.com/0xballo/fui/internal/domain"
)

// LoanLinkDTO is the --json shape of `loan link`.
type LoanLinkDTO struct {
	Loan       string             `json:"loan"`
	Linked     []LoanLinkedDTO    `json:"linked,omitempty"`
	Replaced   []int64            `json:"replaced,omitempty"`
	Prepayment *LoanPrepaymentDTO `json:"prepayment,omitempty"`
}

// LoanLinkedDTO is one payment linked to an installment, with how it was split.
type LoanLinkedDTO struct {
	ID           int64    `json:"id"`
	Due          string   `json:"due"`
	Principal    int64    `json:"principal"`
	Interest     int64    `json:"interest"`
	Fees         int64    `json:"fees"`
	Currency     string   `json:"currency"`
	Warnings     []string `json:"warnings,omitempty"`
	ProposedRate string   `json:"proposed_rate,omitempty"`
}

// LoanPrepaymentDTO is the partial prepayment `loan link --prepayment` booked.
type LoanPrepaymentDTO struct {
	ID           int64  `json:"id"`
	Date         string `json:"date"`
	Amount       int64  `json:"amount"`
	Currency     string `json:"currency"`
	Mode         string `json:"mode"`
	Installments int    `json:"installments"`
}

// split returns the principal, interest and fees a confirm plan books, as positive minor units.
func split(c lending.ConfirmPlan) (principal, interest, fees int64) {
	principal = c.In.Amount.Minor()
	interest = -c.Expense.Amount.Minor()
	fees = -c.Fee.Amount.Minor()
	if c.Principal.Kind == domain.KindInterest {
		interest = -c.Principal.Amount.Minor()
	}
	if c.Principal.Kind == domain.KindFee {
		fees = -c.Principal.Amount.Minor()
	}
	return principal, interest, fees
}

func loanLinkDTO(p lending.LinkPlan) LoanLinkDTO {
	var out LoanLinkDTO
	for _, c := range p.Installments {
		out.Loan = c.Loan.Loan.Name
		pr, in, fe := split(c)
		d := LoanLinkedDTO{
			ID: int64(c.Principal.ID), Due: c.Due.String(), Principal: pr, Interest: in, Fees: fe,
			Currency: c.Principal.Amount.Currency().Code(), Warnings: c.Warnings,
		}
		if c.ProposedRate != 0 {
			d.ProposedRate = c.ProposedRate.String()
		}
		out.Linked = append(out.Linked, d)
	}
	for _, id := range p.Replaced {
		out.Replaced = append(out.Replaced, int64(id))
	}
	if pp := p.Prepayment; pp != nil {
		out.Loan = pp.Event.Loan.Name
		mode := ""
		if pp.Event.Event.PrepayMode != nil {
			mode = string(*pp.Event.Event.PrepayMode)
		}
		out.Prepayment = &LoanPrepaymentDTO{
			ID: int64(pp.Out.ID), Date: pp.Out.Date.String(), Amount: pp.In.Amount.Minor(),
			Currency: pp.In.Amount.Currency().Code(), Mode: mode, Installments: len(pp.Event.Schedule.Installments),
		}
	}
	return out
}

// WriteLoanLink renders what `loan link` booked: each payment with the installment it pays and its
// split, or the prepayment and the length of the schedule it produced.
func WriteLoanLink(w io.Writer, f Format, loc domain.Locale, p lending.LinkPlan) error {
	dto := loanLinkDTO(p)
	if f == JSON {
		return WriteJSON(w, dto)
	}
	if dto.Prepayment != nil {
		pp := dto.Prepayment
		t := Rows{
			Header: []string{"ID", "DATE", "PREPAID", "MODE", "INSTALLMENTS_LEFT"},
			Body: [][]string{{
				fmt.Sprint(pp.ID), dateCell(f, p.Prepayment.Out.Date, loc), moneyCell(f, p.Prepayment.In.Amount, loc),
				pp.Mode, fmt.Sprint(pp.Installments),
			}},
		}
		if f == CSV {
			return WriteCSV(w, t)
		}
		return WriteTable(w, t, false)
	}
	t := Rows{Header: []string{"ID", "DUE", "PRINCIPAL", "INTEREST", "FEES", "WARNING"}, MoneyCols: []int{2, 3, 4}}
	for i, c := range p.Installments {
		d := dto.Linked[i]
		cur := c.Principal.Amount.Currency()
		cell := func(minor int64) string {
			m, err := domain.NewMoney(minor, cur)
			if err != nil {
				return ""
			}
			return moneyCell(f, m, loc)
		}
		warn := ""
		if len(d.Warnings) > 0 {
			warn = d.Warnings[0]
		}
		t.Body = append(t.Body, []string{
			fmt.Sprint(d.ID), dateCell(f, c.Due, loc), cell(d.Principal), cell(d.Interest), cell(d.Fees), warn,
		})
	}
	if f == CSV {
		return WriteCSV(w, t)
	}
	return WriteTable(w, t, false)
}
