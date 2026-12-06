package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
)

// LoanView is the CLI-resolved shape of one loan: the domain loan plus the liability account and
// the debit account name, which the CLI has already looked up (Loan.DebitAccount is only an ID).
type LoanView struct {
	Loan             domain.Loan
	Account          domain.Account // liability account
	DebitAccountName string
	Events           []domain.LoanEvent
}

// LoanEventDTO is the --json shape of one loan event.
type LoanEventDTO struct {
	Kind          string `json:"kind"`
	Date          string `json:"date"`
	NewRateBP     int64  `json:"new_rate_bp,omitempty"`
	NewTermMonths int    `json:"new_term_months,omitempty"`
	Prepaid       int64  `json:"prepaid,omitempty"`
	Mode          string `json:"mode,omitempty"`
}

func loanEventDTO(e domain.LoanEvent) LoanEventDTO {
	out := LoanEventDTO{Kind: string(e.Kind), Date: e.EventDate.String()}
	if e.NewRate != nil {
		out.NewRateBP = e.NewRate.BasisPoints()
	}
	if e.NewTermMonths != nil {
		out.NewTermMonths = *e.NewTermMonths
	}
	if e.PrepaidAmount != nil {
		out.Prepaid = e.PrepaidAmount.Minor()
	}
	if e.PrepayMode != nil {
		out.Mode = string(*e.PrepayMode)
	}
	return out
}

// LoanDTO is the --json shape of one loan.
type LoanDTO struct {
	ID               int64          `json:"id"`
	Name             string         `json:"name"`
	Kind             string         `json:"kind"`
	Principal        int64          `json:"principal"`
	Currency         string         `json:"currency"`
	DisbursedOn      string         `json:"disbursed_on"`
	TermMonths       int            `json:"term_months"`
	RateType         string         `json:"rate_type"`
	DebitAccount     string         `json:"debit_account"`
	LiabilityAccount string         `json:"liability_account"`
	InstallmentFee   int64          `json:"installment_fee"`
	Events           []LoanEventDTO `json:"events,omitempty"`
}

func loanDTO(v LoanView) LoanDTO {
	out := LoanDTO{
		ID:               int64(v.Loan.ID),
		Name:             v.Loan.Name,
		Kind:             string(v.Loan.Kind),
		Principal:        v.Loan.Principal.Minor(),
		Currency:         v.Loan.Principal.Currency().Code(),
		DisbursedOn:      v.Loan.DisbursedOn.String(),
		TermMonths:       v.Loan.TermMonths,
		RateType:         string(v.Loan.RateType),
		DebitAccount:     v.DebitAccountName,
		LiabilityAccount: v.Account.Name,
		InstallmentFee:   v.Loan.InstallmentFee.Minor(),
	}
	for _, e := range v.Events {
		out.Events = append(out.Events, loanEventDTO(e))
	}
	return out
}

func loanRows(v LoanView, f Format, loc domain.Locale) Rows {
	return Rows{
		Header: []string{"FIELD", "VALUE"},
		Body: [][]string{
			{"name", v.Loan.Name},
			{"kind", string(v.Loan.Kind)},
			{"principal", moneyCell(f, v.Loan.Principal, loc)},
			{"disbursed_on", dateCell(f, v.Loan.DisbursedOn, loc)},
			{"term_months", fmt.Sprint(v.Loan.TermMonths)},
			{"rate_type", string(v.Loan.RateType)},
			{"debit_account", v.DebitAccountName},
			{"liability_account", v.Account.Name},
			{"installment_fee", feeCell(f, v.Loan, loc)},
		},
	}
}

// feeCell renders the loan's installment fee, zero in the principal currency when it has none.
func feeCell(f Format, l domain.Loan, loc domain.Locale) string {
	fee := l.InstallmentFee
	if fee.Currency().IsZero() {
		zero, err := domain.NewMoney(0, l.Principal.Currency())
		if err != nil {
			return ""
		}
		fee = zero
	}
	return moneyCell(f, fee, loc)
}

func loanEventRows(events []domain.LoanEvent, f Format, loc domain.Locale) Rows {
	t := Rows{Header: []string{"KIND", "DATE", "RATE", "TERM_MONTHS", "PREPAID", "MODE"}}
	for _, e := range events {
		rate, term, prepaid, mode := "", "", "", ""
		if e.NewRate != nil {
			rate = e.NewRate.String()
		}
		if e.NewTermMonths != nil {
			term = fmt.Sprint(*e.NewTermMonths)
		}
		if e.PrepaidAmount != nil {
			prepaid = moneyCell(f, *e.PrepaidAmount, loc)
		}
		if e.PrepayMode != nil {
			mode = string(*e.PrepayMode)
		}
		t.Body = append(t.Body, []string{string(e.Kind), dateCell(f, e.EventDate, loc), rate, term, prepaid, mode})
	}
	return t
}

// loanCSVRows is the single FIELD,VALUE table of --csv: the overview, then one "event" row per
// event (a CSV document cannot hold two tables).
func loanCSVRows(v LoanView) Rows {
	t := loanRows(v, CSV, domain.Locale(""))
	for _, e := range loanEventRows(v.Events, CSV, domain.Locale("")).Body {
		t.Body = append(t.Body, []string{"event", strings.Join(e, ";")})
	}
	return t
}

// WriteLoan renders one loan's overview and, when present, its events.
func WriteLoan(w io.Writer, f Format, loc domain.Locale, v LoanView) error {
	if f == JSON {
		return WriteJSON(w, loanDTO(v))
	}
	if f == CSV {
		return WriteCSV(w, loanCSVRows(v))
	}
	if err := WriteTable(w, loanRows(v, f, loc), false); err != nil {
		return err
	}
	if len(v.Events) == 0 {
		return nil
	}
	return WriteTable(w, loanEventRows(v.Events, f, loc), false)
}

// InstallmentDTO is the --json shape of one installment.
type InstallmentDTO struct {
	Due       string `json:"due"`
	Principal int64  `json:"principal"`
	Interest  int64  `json:"interest"`
	Fees      int64  `json:"fees"`
	Remaining int64  `json:"remaining"`
}

func installmentDTO(i domain.Installment) InstallmentDTO {
	return InstallmentDTO{
		Due: i.Due.String(), Principal: i.Principal.Minor(), Interest: i.Interest.Minor(),
		Fees: i.Fees.Minor(), Remaining: i.Remaining.Minor(),
	}
}

// ScheduleDTO is the --json shape of one schedule version.
type ScheduleDTO struct {
	Origin       string           `json:"origin"`
	RateBP       int64            `json:"rate_bp"`
	ValidFrom    string           `json:"valid_from"`
	Installments []InstallmentDTO `json:"installments"`
}

func scheduleDTO(s domain.Schedule) ScheduleDTO {
	out := ScheduleDTO{Origin: string(s.Origin), RateBP: s.Rate.BasisPoints(), ValidFrom: s.ValidFrom.String()}
	for _, i := range s.Installments {
		out.Installments = append(out.Installments, installmentDTO(i))
	}
	return out
}

func scheduleRows(s domain.Schedule, f Format, loc domain.Locale) Rows {
	t := Rows{Header: []string{"DUE", "PRINCIPAL", "INTEREST", "FEES", "REMAINING"}, MoneyCols: []int{1, 2, 3, 4}}
	for _, i := range s.Installments {
		t.Body = append(t.Body, []string{
			dateCell(f, i.Due, loc), moneyCell(f, i.Principal, loc), moneyCell(f, i.Interest, loc),
			moneyCell(f, i.Fees, loc), moneyCell(f, i.Remaining, loc),
		})
	}
	return t
}

// WriteLoanSchedule renders one schedule version with its installments.
func WriteLoanSchedule(w io.Writer, f Format, loc domain.Locale, s domain.Schedule) error {
	if f == JSON {
		return WriteJSON(w, scheduleDTO(s))
	}
	if f == CSV {
		return WriteCSV(w, scheduleRows(s, f, loc))
	}
	return WriteTable(w, scheduleRows(s, f, loc), false)
}

// LoanConfirmDTO is the --json shape of `loan confirm`.
type LoanConfirmDTO struct {
	Transaction  TransactionDTO `json:"transaction"`
	Warnings     []string       `json:"warnings,omitempty"`
	ProposedRate string         `json:"proposed_rate,omitempty"`
}

// WriteLoanConfirm renders the transaction `loan confirm` booked, any schedule-mismatch warnings
// and the rate that would have produced the actual debited amount, when the service proposed one.
func WriteLoanConfirm(
	w io.Writer, f Format, loc domain.Locale, color bool,
	warnings []string, proposedRate domain.AnnualRate, tx app.TxView,
) error {
	if f == JSON {
		dto := LoanConfirmDTO{Transaction: transactionDTO(tx), Warnings: warnings}
		if proposedRate != 0 {
			dto.ProposedRate = proposedRate.String()
		}
		return WriteJSON(w, dto)
	}
	for _, msg := range warnings {
		if _, err := fmt.Fprintln(w, "Warning: "+msg); err != nil {
			return fmt.Errorf("write loan confirm warning: %w", err)
		}
	}
	if proposedRate != 0 {
		_, err := fmt.Fprintf(w, "Proposed rate: %s (not applied; record a rate_change event to adopt it)\n", proposedRate)
		if err != nil {
			return fmt.Errorf("write loan confirm proposed rate: %w", err)
		}
	}
	return WriteTx(w, f, loc, color, tx)
}
