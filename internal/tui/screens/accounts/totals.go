package accounts

import (
	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/investing"
	"github.com/0xballo/fui/internal/domain"
)

// totals holds the rendered total line under each section.
type totals struct{ wealth, loans string }

const totalNA = "Total n/a"

// sectionTotals sums the base-currency values of the net-worth lines per section; a nil net worth
// (no base currency or missing rate) yields "Total n/a".
func sectionTotals(nw *app.NetWorth, loc domain.Locale) totals {
	if nw == nil {
		return totals{wealth: totalNA, loans: totalNA}
	}
	zero, err := domain.NewMoney(0, nw.Base)
	if err != nil {
		return totals{wealth: totalNA, loans: totalNA}
	}
	wealth, loans := zero, zero
	for _, l := range nw.Lines {
		target := &wealth
		if l.Account.Kind == domain.AccountLoan {
			target = &loans
		}
		sum, err := target.Add(l.Converted)
		if err != nil {
			return totals{wealth: totalNA, loans: totalNA}
		}
		*target = sum
	}
	return totals{
		wealth: "Total " + domain.FormatAmount(wealth, loc) + " " + nw.Base.Code(),
		loans:  "Total " + domain.FormatAmount(loans, loc) + " " + nw.Base.Code(),
	}
}

// noPositions marks an account that holds no securities in the positions column.
const noPositions = "-"

// positionTotals holds the market value of the held securities per account name, already
// formatted, and the grand total line; an empty total means no account holds a position.
type positionTotals struct {
	byAccount map[string]string
	total     string
}

// sumPositions adds up the base-currency market values of the held lines per account. A held
// security without a price makes its account, and the grand total, "n/a": a partial sum would
// understate the holdings.
func sumPositions(lines []investing.PositionLine, loc domain.Locale) positionTotals {
	held := map[string][]domain.Money{}
	var all []domain.Money
	out := positionTotals{byAccount: map[string]string{}}
	for _, l := range lines {
		if l.Position.Quantity.IsZero() {
			continue
		}
		name := l.Account.Name
		if _, seen := held[name]; !seen {
			held[name] = []domain.Money{}
		}
		if !l.Position.HasPrice {
			out.byAccount[name] = "n/a"
			out.total = "Positions n/a"
			continue
		}
		held[name] = append(held[name], l.Value)
		all = append(all, l.Value)
	}
	for name, values := range held {
		if _, na := out.byAccount[name]; na {
			continue
		}
		out.byAccount[name] = "n/a"
		if sum, ok := sumMoney(values); ok {
			out.byAccount[name] = domain.FormatAmount(sum, loc)
		}
	}
	if len(held) == 0 || out.total != "" {
		return out
	}
	out.total = "Positions n/a"
	if sum, ok := sumMoney(all); ok {
		out.total = "Positions " + domain.FormatAmount(sum, loc) + " " + sum.Currency().Code()
	}
	return out
}

// sumMoney adds non-empty values of one currency; it reports false on a currency mismatch.
func sumMoney(values []domain.Money) (domain.Money, bool) {
	if len(values) == 0 {
		return domain.Money{}, false
	}
	sum := values[0]
	for _, v := range values[1:] {
		s, err := sum.Add(v)
		if err != nil {
			return domain.Money{}, false
		}
		sum = s
	}
	return sum, true
}
