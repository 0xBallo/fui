package render

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/reporting"
	"github.com/0xballo/fui/internal/domain"
)

const chartWidth = 32

// WriteForecast renders the forecast: one column per account, the total, and an ALERT column
// that marks the first day an account (or the total) falls below zero or the minimum balance.
func WriteForecast(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.ForecastResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	format := func(a reporting.Amount) (string, error) {
		m, err := moneyFromAmount(a)
		if err != nil {
			return "", err
		}
		if f == CSV {
			return FormatMoneyMachine(m), nil
		}
		return FormatMoney(m, loc), nil
	}
	showChart := chart && f != CSV
	rows := forecastHeader(out, showChart)
	byAccount := forecastSeriesByDate(out)
	bars := barsFromPoints(out.Total)
	for i, point := range out.Total {
		row := []string{point.Date}
		for _, series := range byAccount {
			cell := ""
			if a, ok := series[point.Date]; ok {
				var err error
				if cell, err = format(a); err != nil {
					return err
				}
			}
			row = append(row, cell)
		}
		total, err := format(point.Amount)
		if err != nil {
			return err
		}
		row = append(row, total)
		if showChart {
			row = append(row, bars[i])
		}
		rows.Body = append(rows.Body, append(row, ""))
	}
	markForecastAlerts(rows.Body, out)
	if f == CSV {
		return WriteCSV(w, rows)
	}
	return WriteTable(w, rows, color)
}

// forecastHeader builds the table header: date, one column per account, total, chart, alert.
func forecastHeader(out reporting.ForecastResult, chart bool) Rows {
	header := []string{"DATE"}
	moneyCols := []int{}
	for _, acct := range out.Accounts {
		header = append(header, acct.Account)
		moneyCols = append(moneyCols, len(header)-1)
	}
	header = append(header, "TOTAL")
	moneyCols = append(moneyCols, len(header)-1)
	if chart {
		header = append(header, "CHART")
	}
	return Rows{Header: append(header, "ALERT"), MoneyCols: moneyCols}
}

// forecastSeriesByDate indexes the series of every account by date.
func forecastSeriesByDate(out reporting.ForecastResult) []map[string]reporting.Amount {
	byAccount := make([]map[string]reporting.Amount, len(out.Accounts))
	for i, acct := range out.Accounts {
		byAccount[i] = make(map[string]reporting.Amount, len(acct.Series))
		for _, point := range acct.Series {
			byAccount[i][point.Date] = point.Amount
		}
	}
	return byAccount
}

// markForecastAlerts writes the first-below-zero / first-below-minimum notes of the total and of
// each account in the ALERT cell (the last one) of the first row dated on or after the day.
func markForecastAlerts(body [][]string, out reporting.ForecastResult) {
	mark := func(day, note string) {
		if day == "" {
			return
		}
		for _, row := range body {
			if row[0] >= day {
				last := len(row) - 1
				if row[last] != "" {
					row[last] += "; "
				}
				row[last] += note
				return
			}
		}
	}
	mark(out.FirstBelowZero, "total below zero")
	mark(out.FirstBelowMin, "total below minimum")
	for _, acct := range out.Accounts {
		mark(acct.FirstBelowZero, acct.Account+" below zero")
		mark(acct.FirstBelowMin, acct.Account+" below minimum")
	}
}

// WriteSeriesReport renders a date/amount analytics series.
func WriteSeriesReport(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.SeriesResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	if f == CSV {
		rows := Rows{Header: []string{"DATE", "AMOUNT"}, MoneyCols: []int{1}}
		for _, point := range out.Points {
			m, err := moneyFromAmount(point.Amount)
			if err != nil {
				return err
			}
			rows.Body = append(rows.Body, []string{point.Date, FormatMoneyMachine(m)})
		}
		return WriteCSV(w, rows)
	}
	rows := Rows{Header: []string{"DATE", "AMOUNT"}, MoneyCols: []int{1}}
	if chart {
		rows.Header = []string{"DATE", "AMOUNT", "CHART"}
	}
	bars := barsFromPoints(out.Points)
	for i, point := range out.Points {
		m, err := moneyFromAmount(point.Amount)
		if err != nil {
			return err
		}
		row := []string{point.Date, FormatMoney(m, loc)}
		if chart {
			row = append(row, bars[i])
		}
		rows.Body = append(rows.Body, row)
	}
	return WriteTable(w, rows, color)
}

// WriteDebtReport renders the remaining-debt report.
func WriteDebtReport(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.DebtResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	if f == CSV {
		return WriteSeriesReport(w, CSV, loc, color, out.SeriesResult, chart)
	}
	if _, err := fmt.Fprintf(w, "Loan: %s\n", out.Loan); err != nil {
		return fmt.Errorf("write debt title: %w", err)
	}
	return WriteSeriesReport(w, Table, loc, color, out.SeriesResult, chart)
}

// WriteInterestReport renders the interest-paid report.
func WriteInterestReport(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.InterestResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	if f == CSV {
		rows := Rows{Header: []string{"LOAN", "YEAR", "INTEREST", "FEES"}, MoneyCols: []int{2, 3}}
		for _, row := range out.Rows {
			interest, err := moneyFromAmount(row.Interest)
			if err != nil {
				return err
			}
			fees, err := moneyFromAmount(row.Fees)
			if err != nil {
				return err
			}
			rows.Body = append(rows.Body, []string{
				row.Loan, strconv.Itoa(row.Year), FormatMoneyMachine(interest), FormatMoneyMachine(fees),
			})
		}
		return WriteCSV(w, rows)
	}
	rows := Rows{Header: []string{"LOAN", "YEAR", "INTEREST", "FEES"}, MoneyCols: []int{2, 3}}
	values := make([]int64, 0, len(out.Rows))
	for _, row := range out.Rows {
		values = append(values, row.Interest.Minor)
	}
	bars := barStrings(values)
	if chart {
		rows.Header = []string{"LOAN", "YEAR", "INTEREST", "FEES", "CHART"}
	}
	for i, row := range out.Rows {
		interest, err := moneyFromAmount(row.Interest)
		if err != nil {
			return err
		}
		fees, err := moneyFromAmount(row.Fees)
		if err != nil {
			return err
		}
		body := []string{row.Loan, strconv.Itoa(row.Year), FormatMoney(interest, loc), FormatMoney(fees, loc)}
		if chart {
			body = append(body, bars[i])
		}
		rows.Body = append(rows.Body, body)
	}
	return WriteTable(w, rows, color)
}

// WritePayeesReport renders the top-payees report.
func WritePayeesReport(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.PayeesResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	if f == CSV {
		rows := Rows{Header: []string{"PAYEE", "TOTAL", "COUNT"}, MoneyCols: []int{1}}
		for _, row := range out.Rows {
			total, err := moneyFromAmount(row.Total)
			if err != nil {
				return err
			}
			rows.Body = append(rows.Body, []string{row.Payee, FormatMoneyMachine(total), strconv.Itoa(row.Count)})
		}
		totalMoney, err := moneyFromAmount(out.Total)
		if err != nil {
			return err
		}
		rows.Body = append(rows.Body, []string{"TOTAL", FormatMoneyMachine(totalMoney), strconv.Itoa(len(out.Rows))})
		return WriteCSV(w, rows)
	}
	rows := Rows{Header: []string{"PAYEE", "TOTAL", "COUNT"}, MoneyCols: []int{1}}
	values := make([]int64, 0, len(out.Rows))
	for _, row := range out.Rows {
		values = append(values, row.Total.Minor)
	}
	bars := barStrings(values)
	if chart {
		rows.Header = []string{"PAYEE", "TOTAL", "COUNT", "CHART"}
	}
	for i, row := range out.Rows {
		total, err := moneyFromAmount(row.Total)
		if err != nil {
			return err
		}
		body := []string{row.Payee, FormatMoney(total, loc), strconv.Itoa(row.Count)}
		if chart {
			body = append(body, bars[i])
		}
		rows.Body = append(rows.Body, body)
	}
	totalMoney, err := moneyFromAmount(out.Total)
	if err != nil {
		return err
	}
	totalRow := []string{"TOTAL", FormatMoney(totalMoney, loc), strconv.Itoa(len(out.Rows))}
	if chart {
		totalRow = append(totalRow, "")
	}
	rows.Body = append(rows.Body, totalRow)
	return WriteTable(w, rows, color)
}

// WriteBudgetReport renders the budget-vs-actual report.
func WriteBudgetReport(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.BudgetResult, chart bool,
) error {
	if f == JSON {
		return WriteJSON(w, out)
	}
	if f == CSV {
		return writeBudgetCSV(w, out)
	}
	return writeBudgetTable(w, loc, color, out, chart)
}

func writeBudgetCSV(w io.Writer, out reporting.BudgetResult) error {
	rows := Rows{Header: []string{"BUDGET", "BUDGETED", "SPENT", "REMAINING", "STATE"}, MoneyCols: []int{1, 2, 3}}
	for _, line := range out.Lines {
		budgeted, err := moneyFromAmount(line.Budgeted)
		if err != nil {
			return err
		}
		spent, err := moneyFromAmount(line.Spent)
		if err != nil {
			return err
		}
		remaining, err := moneyFromAmount(line.Remaining)
		if err != nil {
			return err
		}
		rows.Body = append(rows.Body, []string{
			line.Budget, FormatMoneyMachine(budgeted), FormatMoneyMachine(spent), FormatMoneyMachine(remaining), line.State,
		})
	}
	return WriteCSV(w, rows)
}

func writeBudgetTable(w io.Writer, loc domain.Locale, color bool, out reporting.BudgetResult, chart bool) error {
	rows := Rows{Header: []string{"BUDGET", "BUDGETED", "SPENT", "REMAINING", "STATE"}, MoneyCols: []int{1, 2, 3}}
	values := make([]int64, 0, len(out.Lines))
	for _, line := range out.Lines {
		values = append(values, line.Spent.Minor)
	}
	bars := barStrings(values)
	if chart {
		rows.Header = []string{"BUDGET", "BUDGETED", "SPENT", "REMAINING", "STATE", "CHART"}
	}
	for i, line := range out.Lines {
		budgeted, err := moneyFromAmount(line.Budgeted)
		if err != nil {
			return err
		}
		spent, err := moneyFromAmount(line.Spent)
		if err != nil {
			return err
		}
		remaining, err := moneyFromAmount(line.Remaining)
		if err != nil {
			return err
		}
		body := []string{
			line.Budget,
			FormatMoney(budgeted, loc),
			FormatMoney(spent, loc),
			FormatMoney(remaining, loc),
			line.State,
		}
		if chart {
			body = append(body, bars[i])
		}
		rows.Body = append(rows.Body, body)
	}
	return WriteTable(w, rows, color)
}

// WriteSavedReport renders one saved report definition.
func WriteSavedReport(w io.Writer, f Format, loc domain.Locale, color bool, saved app.SavedReport) error {
	if f == JSON {
		return WriteJSON(w, toSavedReportDTO(saved))
	}
	return WriteSavedReportList(w, f, loc, color, []app.SavedReport{saved})
}

// WriteSavedReportList renders saved report definitions.
func WriteSavedReportList(w io.Writer, f Format, _ domain.Locale, color bool, rows []app.SavedReport) error {
	if f == JSON {
		out := make([]savedReportDTO, len(rows))
		for i, row := range rows {
			out[i] = toSavedReportDTO(row)
		}
		return WriteJSON(w, out)
	}
	table := Rows{Header: []string{"NAME", "KIND", "PARAMS"}}
	for _, row := range rows {
		table.Body = append(table.Body, []string{row.Name, row.Kind, row.ParamsJSON})
	}
	return WriteTable(w, table, color)
}

type savedReportDTO struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	ParamsJSON string `json:"params_json"`
}

func toSavedReportDTO(row app.SavedReport) savedReportDTO {
	return savedReportDTO{
		ID: int64(row.ID), Name: row.Name, Kind: row.Kind, ParamsJSON: row.ParamsJSON,
	}
}

// WriteSavedReportResult renders the result of running a saved report.
func WriteSavedReportResult(
	w io.Writer, f Format, loc domain.Locale, color bool, out reporting.SavedResult, chart bool,
) error {
	if f == JSON {
		// The v1 category and cash-flow results carry domain types: encode their DTO, not the raw struct.
		switch d := out.Data.(type) {
		case reporting.SpendingResult:
			out.Data = spendingDTO(d)
		case reporting.CashFlowResult:
			out.Data = cashFlowDTO(d)
		}
		return WriteJSON(w, out)
	}
	return writeResultData(w, f, loc, color, chart, out.Data)
}

func barsFromPoints(points []reporting.Point) []string {
	values := make([]int64, len(points))
	for i, point := range points {
		values[i] = point.Amount.Minor
	}
	return barStrings(values)
}

func barStrings(values []int64) []string {
	if len(values) == 0 {
		return nil
	}
	var maxAbs int64
	for _, value := range values {
		abs := int64(math.Abs(float64(value)))
		if abs > maxAbs {
			maxAbs = abs
		}
	}
	out := make([]string, len(values))
	if maxAbs == 0 {
		return out
	}
	for i, value := range values {
		abs := int64(math.Abs(float64(value)))
		fill := int(float64(abs) / float64(maxAbs) * chartWidth)
		if fill == 0 && abs > 0 {
			fill = 1
		}
		out[i] = strings.Repeat("█", fill)
	}
	return out
}

func moneyFromAmount(a reporting.Amount) (domain.Money, error) {
	currency, err := domain.ParseCurrency(a.Currency)
	if err != nil {
		return domain.Money{}, fmt.Errorf("parse currency %q: %w", a.Currency, err)
	}
	money, err := domain.NewMoney(a.Minor, currency)
	if err != nil {
		return domain.Money{}, err
	}
	return money, nil
}
