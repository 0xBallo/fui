package accounts_test

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/investing"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/tui/screens"
	"github.com/0xballo/fui/internal/tui/screens/accounts"
	"github.com/0xballo/fui/internal/tui/screens/screentest"
	"github.com/0xballo/fui/internal/tui/theme"
)

type positionsStub struct {
	accounts.PositionsUseCases
	linesByAccount map[string][]investing.PositionLine
	planReq        investing.SetPriceRequest
	applyCount     int
}

func (s *positionsStub) ListPositions(_ context.Context, req investing.PositionsRequest) ([]investing.PositionLine, error) {
	return s.linesByAccount[req.Account], nil
}

func (s *positionsStub) PlanSetPrice(_ context.Context, req investing.SetPriceRequest) (investing.SetPricePlan, error) {
	s.planReq = req
	return investing.SetPricePlan{}, nil
}

func (s *positionsStub) ApplySetPrice(context.Context, investing.SetPricePlan) error {
	s.applyCount++
	return nil
}

func TestAccountsInvestmentPositionsAndPriceEntry(t *testing.T) {
	fx := screentest.New(t)
	fx.Account(t, app.AddAccountRequest{
		Name: "Broker", Kind: "investment", Currency: "EUR", OpeningBalance: "0", OpenedOn: "2026-01-01",
	})

	positions := &positionsStub{
		linesByAccount: map[string][]investing.PositionLine{
			"Broker": {{
				Account:  domain.Account{Name: "Broker", Kind: domain.AccountInvestment},
				Security: domain.Security{ID: 1, Name: "VWCE ETF"},
				Position: domain.Position{
					Quantity:    mustQuantity(t, "10", 0),
					AvgCost:     mustMoney(t, 100_00, "EUR"),
					HasPrice:    true,
					LastPrice:   mustPrice(t, 110_00, "EUR"),
					MarketValue: mustMoney(t, 1_100_00, "EUR"),
					Unrealized:  mustMoney(t, 100_00, "EUR"),
				},
			}},
		},
	}

	m := accounts.New(fx.Service, domain.LocaleENUS, theme.Default())
	m.SetPositionsUseCases(positions)
	scr := screens.Screen(m)
	scr.SetSize(100, 30)
	scr = run(t, scr, scr.Init())

	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	view := scr.View()
	if !strings.Contains(view, "Positions") || !strings.Contains(view, "VWCE ETF") || !strings.Contains(view, "P&L") {
		t.Fatalf("expected positions table in investment account detail, got:\n%s", view)
	}

	scr, _ = sendRunes(scr, "p")
	if !strings.Contains(scr.View(), "Set manual price") {
		t.Fatalf("expected manual price form, got:\n%s", scr.View())
	}

	scr, _ = sendRunes(scr, "111.50")
	scr, _ = sendKey(scr, tea.KeyEnter) // price -> date
	scr, cmd = sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	if positions.applyCount != 1 {
		t.Fatalf("ApplySetPrice calls = %d, want 1", positions.applyCount)
	}
	if positions.planReq.Security != "VWCE ETF" || positions.planReq.Price != "111.50" {
		t.Fatalf("PlanSetPrice req = %+v", positions.planReq)
	}
	if !strings.Contains(scr.View(), "Positions") {
		t.Fatalf("expected to return to detail view after setting price, got:\n%s", scr.View())
	}
}

func TestAccountsPriceEntryRequiresPrice(t *testing.T) {
	fx := screentest.New(t)
	fx.Account(t, app.AddAccountRequest{
		Name: "Broker", Kind: "investment", Currency: "EUR", OpeningBalance: "0", OpenedOn: "2026-01-01",
	})
	positions := &positionsStub{
		linesByAccount: map[string][]investing.PositionLine{
			"Broker": {{
				Account:  domain.Account{Name: "Broker", Kind: domain.AccountInvestment},
				Security: domain.Security{ID: 1, Name: "VWCE ETF"},
				Position: domain.Position{Quantity: mustQuantity(t, "1", 0), AvgCost: mustMoney(t, 100_00, "EUR")},
			}},
		},
	}

	m := accounts.New(fx.Service, domain.LocaleENUS, theme.Default())
	m.SetPositionsUseCases(positions)
	scr := screens.Screen(m)
	scr.SetSize(100, 30)
	scr = run(t, scr, scr.Init())

	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	scr, _ = sendRunes(scr, "p")
	scr, _ = sendKey(scr, tea.KeyEnter) // price -> date
	scr, _ = sendKey(scr, tea.KeyEnter) // submit with empty price
	if !strings.Contains(scr.View(), "Price is required.") {
		t.Fatalf("expected required-price validation, got:\n%s", scr.View())
	}
	if positions.applyCount != 0 {
		t.Fatalf("ApplySetPrice calls = %d, want 0", positions.applyCount)
	}
}

func TestAccountsPriceBindingHiddenWhenFeatureMissing(t *testing.T) {
	fx := screentest.New(t)
	without := accounts.New(fx.Service, domain.LocaleENUS, theme.Default())
	if containsBinding(without.KeyMap(), "set price") {
		t.Fatalf("price key should stay hidden when positions use cases are not set")
	}
	with := accounts.New(fx.Service, domain.LocaleENUS, theme.Default())
	with.SetPositionsUseCases(&positionsStub{})
	if !containsBinding(with.KeyMap(), "set price") {
		t.Fatalf("expected price key when positions use cases are set")
	}
}

func containsBinding(bindings []key.Binding, desc string) bool {
	for _, b := range bindings {
		if b.Help().Desc == desc {
			return true
		}
	}
	return false
}

func mustMoney(t *testing.T, minor int64, code string) domain.Money {
	t.Helper()
	cur, err := domain.ParseCurrency(code)
	if err != nil {
		t.Fatalf("ParseCurrency(%q): %v", code, err)
	}
	m, err := domain.NewMoney(minor, cur)
	if err != nil {
		t.Fatalf("NewMoney(%d, %q): %v", minor, code, err)
	}
	return m
}

func mustQuantity(t *testing.T, value string, scale int) domain.Quantity {
	t.Helper()
	q, err := domain.ParseQuantity(value, scale)
	if err != nil {
		t.Fatalf("ParseQuantity(%q, %d): %v", value, scale, err)
	}
	return q
}

func mustPrice(t *testing.T, minor int64, code string) domain.Price {
	t.Helper()
	c, err := domain.ParseCurrency(code)
	if err != nil {
		t.Fatalf("ParseCurrency: %v", err)
	}
	p, err := domain.NewPrice(minor, c.Decimals(), c)
	if err != nil {
		t.Fatalf("NewPrice: %v", err)
	}
	return p
}

func TestAccountsPositionsColumnAndTotal(t *testing.T) {
	line := func(account, security string, value int64, priced bool) investing.PositionLine {
		pos := domain.Position{Quantity: mustQuantity(t, "10", 0), HasPrice: priced}
		var v domain.Money
		if priced {
			v = mustMoney(t, value, "EUR")
		}
		return investing.PositionLine{
			Account:  domain.Account{Name: account, Kind: domain.AccountInvestment},
			Security: domain.Security{Name: security},
			Position: pos,
			Value:    v,
		}
	}
	tests := []struct {
		name  string
		lines []investing.PositionLine
		want  []string
		avoid []string
	}{
		{
			name:  "priced positions are summed per account and in total",
			lines: []investing.PositionLine{line("Broker", "VWCE", 1_100_00, true), line("Broker", "BTP", 950_25, true)},
			want:  []string{"2,050.25", "Positions 2,050.25 EUR"},
		},
		{
			name:  "an unpriced holding makes the account and the total n/a",
			lines: []investing.PositionLine{line("Broker", "VWCE", 1_100_00, true), line("Broker", "BTP", 0, false)},
			want:  []string{"n/a", "Positions n/a"},
		},
		{
			name:  "no positions shows a dash and no total",
			avoid: []string{"Positions "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := screentest.New(t)
			fx.Account(t, app.AddAccountRequest{Name: "Broker", Kind: "investment", Currency: "EUR", OpeningBalance: "0", OpenedOn: "2026-01-01"})
			fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
			m := accounts.New(fx.Service, domain.LocaleENUS, theme.Default())
			m.SetPositionsUseCases(&positionsStub{linesByAccount: map[string][]investing.PositionLine{"": tt.lines}})
			scr := screens.Screen(m)
			scr.SetSize(120, 30)
			scr = run(t, scr, scr.Init())
			view := scr.View()
			if !strings.Contains(view, "Positions") {
				t.Fatalf("missing Positions column:\n%s", view)
			}
			for _, w := range tt.want {
				if !strings.Contains(view, w) {
					t.Errorf("missing %q in:\n%s", w, view)
				}
			}
			for _, a := range tt.avoid {
				if strings.Contains(view, a) {
					t.Errorf("unexpected %q in:\n%s", a, view)
				}
			}
			checking := rowOf(view, "Checking")
			if !strings.HasSuffix(strings.TrimSpace(checking), "-│") {
				t.Errorf("Checking row should end with -: %q", checking)
			}
		})
	}
}

// rowOf returns the first view line mentioning name.
func rowOf(view, name string) string {
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		if strings.Contains(l, name) {
			return l
		}
	}
	return ""
}
