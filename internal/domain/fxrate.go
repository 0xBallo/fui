package domain

// FXRate is a manually entered exchange rate: on Date, one unit of the user's base currency
// is worth Rate units of Currency (1 EUR = 1.0842 USD is stored for USD as 1.0842). Use
// ConvertToBase to turn amounts of Currency into the base currency.
type FXRate struct {
	Currency Currency
	Date     Date
	Rate     Rate
}

// NewFXRate validates and returns an FXRate.
func NewFXRate(c Currency, d Date, r Rate) (FXRate, error) {
	if c.IsZero() {
		return FXRate{}, missingField("currency")
	}
	if d.IsZero() {
		return FXRate{}, missingField("date")
	}
	if _, err := NewRate(r.Scaled()); err != nil {
		return FXRate{}, err
	}
	return FXRate{Currency: c, Date: d, Rate: r}, nil
}
