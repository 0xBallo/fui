package accounts_test

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/tui/screens"
	"github.com/0xballo/fui/internal/tui/screens/accounts"
	"github.com/0xballo/fui/internal/tui/screens/screentest"
	"github.com/0xballo/fui/internal/tui/theme"
)

// run executes cmd and any cmd that Update returns in reaction, until it settles, returning the
// resulting screen. Every tea.Cmd in this screen finishes all its I/O and returns one terminal
// message, so draining one chain is enough.
func run(t *testing.T, scr screens.Screen, cmd tea.Cmd) screens.Screen {
	t.Helper()
	for cmd != nil {
		msg := cmd()
		scr, cmd = scr.Update(msg)
	}
	return scr
}

func sendKey(scr screens.Screen, k rune) (screens.Screen, tea.Cmd) {
	return scr.Update(tea.KeyPressMsg{Code: k})
}

func sendRunes(scr screens.Screen, s string) (screens.Screen, tea.Cmd) {
	return scr.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
}

func newFixture(t *testing.T) (screentest.Fixture, screens.Screen) {
	t.Helper()
	fx := screentest.New(t)
	scr := screens.Screen(accounts.New(fx.Service, domain.LocaleENUS, theme.Default()))
	scr.SetSize(100, 30)
	return fx, scr
}

func TestAccountsLoadAndNavigate(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	fx.Account(t, app.AddAccountRequest{Name: "Savings", Kind: "savings", Currency: "EUR", OpeningBalance: "500", OpenedOn: "2026-01-01"})

	scr = run(t, scr, scr.Init())

	view := scr.View()
	if !strings.Contains(view, "Checking") || !strings.Contains(view, "Savings") {
		t.Fatalf("expected both accounts in view, got:\n%s", view)
	}

	scr, _ = sendKey(scr, tea.KeyDown)
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	detail := scr.View()
	if !strings.Contains(detail, "Savings") {
		t.Fatalf("expected the detail view of Savings, got:\n%s", detail)
	}

	scr, _ = sendKey(scr, tea.KeyEsc)
	if !strings.Contains(scr.View(), "Checking") {
		t.Fatalf("expected to be back on the list after esc")
	}
}

func TestAccountsAddForm(t *testing.T) {
	fx, scr := newFixture(t)
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "a")
	if !strings.Contains(scr.View(), "Add account") {
		t.Fatalf("expected the add form to open, got:\n%s", scr.View())
	}

	scr, _ = sendRunes(scr, "Vault")
	scr, _ = sendKey(scr, tea.KeyEnter) // name -> kind
	scr, _ = sendRunes(scr, "cash")
	scr, _ = sendKey(scr, tea.KeyEnter) // accept the "cash" suggestion
	scr, _ = sendKey(scr, tea.KeyEnter) // kind -> currency
	scr, _ = sendRunes(scr, "EUR")
	scr, _ = sendKey(scr, tea.KeyEnter) // currency -> opening balance
	scr, _ = sendRunes(scr, "250")
	scr, _ = sendKey(scr, tea.KeyEnter) // opening balance -> opened on
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	if !strings.Contains(scr.View(), "Vault") {
		t.Fatalf("expected the new account in the list, got:\n%s", scr.View())
	}

	accts, err := fx.Service.ListAccounts(context.Background(), app.ListAccountsRequest{})
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(accts) != 1 || accts[0].Account.Name != "Vault" {
		t.Fatalf("expected one account named Vault, got %+v", accts)
	}
}

func TestAccountsEditForm(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "1,234.50", OpenedOn: "2026-01-01"})
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "m")
	view := scr.View()
	if !strings.Contains(view, "Edit account") || !strings.Contains(view, "1,234.50") {
		t.Fatalf("expected the edit form prefilled with the opening balance, got:\n%s", view)
	}

	for range len("Checking") {
		scr, _ = sendKey(scr, tea.KeyBackspace)
	}
	scr, _ = sendRunes(scr, "Main")
	scr, _ = sendKey(scr, tea.KeyEnter) // name -> description
	scr, _ = sendRunes(scr, "Daily spending")
	scr, _ = sendKey(scr, tea.KeyEnter) // description -> kind
	scr, _ = sendKey(scr, tea.KeyEnter) // accept the prefilled "checking" suggestion
	scr, _ = sendKey(scr, tea.KeyEnter) // kind -> IBAN
	scr, _ = sendRunes(scr, "DE89370400440532013000")
	scr, _ = sendKey(scr, tea.KeyEnter) // IBAN -> opening balance
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	if !strings.Contains(scr.View(), "Main") {
		t.Fatalf("expected the renamed account in the list, got:\n%s", scr.View())
	}
	got, err := fx.Service.ShowAccount(context.Background(), "Main", "")
	if err != nil {
		t.Fatalf("ShowAccount: %v", err)
	}
	a := got.Account
	if a.Description != "Daily spending" || a.IBAN != "DE89370400440532013000" || a.Kind != domain.AccountChecking ||
		domain.FormatAmount(a.OpeningBalance, domain.LocaleENUS) != "1,234.50" {
		t.Fatalf("unexpected edited account %+v", a)
	}
}

func TestAccountsEditFormWithoutChangesCloses(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "0", OpenedOn: "2026-01-01"})
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "m")
	for range 5 { // the kind field takes one extra enter to accept its suggestion
		scr, _ = sendKey(scr, tea.KeyEnter)
	}
	scr, cmd := sendKey(scr, tea.KeyEnter)
	if cmd != nil {
		t.Fatalf("expected no write when nothing changed")
	}
	if strings.Contains(scr.View(), "Edit account") {
		t.Fatalf("expected the form to close, got:\n%s", scr.View())
	}
}

func TestAccountsArchiveWithConfirm(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "0", OpenedOn: "2026-01-01"})
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "d")
	if !strings.Contains(scr.View(), "Archive") {
		t.Fatalf("expected a confirm dialog, got:\n%s", scr.View())
	}

	scr, _ = sendRunes(scr, "n")
	if strings.Contains(scr.View(), "Archive") {
		t.Fatalf("expected the dialog to close on no")
	}

	scr, _ = sendRunes(scr, "d")
	scr, cmd := sendRunes(scr, "y")
	run(t, scr, cmd)

	accts, err := fx.Service.ListAccounts(context.Background(), app.ListAccountsRequest{})
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(accts) != 0 {
		t.Fatalf("expected the archived account hidden by default, got %+v", accts)
	}
}

func TestAccountsReconcileClosesAtZeroDifference(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	fx.Tx(t, app.AddTxRequest{Account: "Checking", Amount: "-10", Description: "Store", Date: "2026-06-01", Status: "booked"})
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "r")
	if !strings.Contains(scr.View(), "Reconcile account") {
		t.Fatalf("expected reconcile form, got:\n%s", scr.View())
	}

	scr, _ = sendRunes(scr, "90")
	scr, _ = sendKey(scr, tea.KeyEnter) // balance -> date
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	view := scr.View()
	if !strings.Contains(view, "Reconcile preview") || !strings.Contains(view, "Difference: 0.00") {
		t.Fatalf("expected zero-difference preview, got:\n%s", view)
	}

	scr, cmd = sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	if strings.Contains(scr.View(), "Reconcile preview") {
		t.Fatalf("expected reconciliation to close and return to list, got:\n%s", scr.View())
	}

	page, err := fx.Service.ListTx(context.Background(), app.ListTxRequest{Accounts: []string{"Checking"}})
	if err != nil {
		t.Fatalf("ListTx: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Transaction.Status != domain.StatusReconciled {
		t.Fatalf("expected transaction status reconciled, got %+v", page.Items)
	}
}

func TestAccountsReconcileNonZeroStaysPreview(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	fx.Tx(t, app.AddTxRequest{Account: "Checking", Amount: "-10", Description: "Store", Date: "2026-06-01", Status: "booked"})
	scr = run(t, scr, scr.Init())

	scr, _ = sendRunes(scr, "r")
	scr, _ = sendRunes(scr, "95")
	scr, _ = sendKey(scr, tea.KeyEnter)
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)

	scr, _ = sendKey(scr, tea.KeyEnter)
	view := scr.View()
	if !strings.Contains(view, "difference 5.00: tick the remaining transactions") {
		t.Fatalf("expected difference notice on non-zero difference, got:\n%s", view)
	}
}

// reconcileTicking opens the reconcile preview for Checking with two booked transactions.
func reconcileTicking(t *testing.T, balance string) (screentest.Fixture, screens.Screen) {
	t.Helper()
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	fx.Tx(t, app.AddTxRequest{Account: "Checking", Amount: "-10", Description: "Store", Date: "2026-06-01", Status: "booked"})
	fx.Tx(t, app.AddTxRequest{Account: "Checking", Amount: "-5", Description: "Cafe", Date: "2026-06-02", Status: "booked"})
	scr = run(t, scr, scr.Init())
	scr, _ = sendRunes(scr, "r")
	scr, _ = sendRunes(scr, balance)
	scr, _ = sendKey(scr, tea.KeyEnter)
	scr, cmd := sendKey(scr, tea.KeyEnter)
	return fx, run(t, scr, cmd)
}

func TestAccountsReconcileTickAllCloses(t *testing.T) {
	fx, scr := reconcileTicking(t, "85")
	scr, cmd := sendRunes(scr, " ")
	scr = run(t, scr, cmd)
	scr, _ = sendRunes(scr, "j")
	scr, cmd = sendRunes(scr, " ")
	scr = run(t, scr, cmd)
	view := scr.View()
	if strings.Count(view, "[x]") != 2 || !strings.Contains(view, "Difference: 0.00") {
		t.Fatalf("expected both ticked and zero difference, got:\n%s", view)
	}
	scr, cmd = sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	if strings.Contains(scr.View(), "Reconcile preview") {
		t.Fatalf("expected close, got:\n%s", scr.View())
	}
	page, err := fx.Service.ListTx(context.Background(), app.ListTxRequest{Accounts: []string{"Checking"}})
	if err != nil {
		t.Fatalf("ListTx: %v", err)
	}
	for _, it := range page.Items {
		if it.Transaction.Status != domain.StatusReconciled {
			t.Fatalf("expected all reconciled, got %+v", page.Items)
		}
	}
}

func TestAccountsReconcilePartialTickSavesAndUntick(t *testing.T) {
	fx, scr := reconcileTicking(t, "85")
	scr, cmd := sendRunes(scr, " ")
	scr = run(t, scr, cmd)
	if !strings.Contains(scr.View(), "Difference: -5.00") {
		t.Fatalf("expected partial difference, got:\n%s", scr.View())
	}
	scr, cmd = sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	view := scr.View()
	if !strings.Contains(view, "Reconcile preview") || !strings.Contains(view, "difference -5.00: tick the remaining transactions") {
		t.Fatalf("expected no close and a difference notice, got:\n%s", view)
	}

	// Leave and reopen: the stored tick is reloaded and still listed as ticked.
	scr, _ = sendKey(scr, tea.KeyEsc)
	scr, _ = sendRunes(scr, "r")
	scr, _ = sendRunes(scr, "85")
	scr, _ = sendKey(scr, tea.KeyEnter)
	scr, cmd = sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	if strings.Count(scr.View(), "[x]") != 1 {
		t.Fatalf("expected the stored tick, got:\n%s", scr.View())
	}

	scr, cmd = sendRunes(scr, " ")
	scr = run(t, scr, cmd)
	if strings.Contains(scr.View(), "[x]") || !strings.Contains(scr.View(), "Difference: -15.00") {
		t.Fatalf("expected untick to restore the difference, got:\n%s", scr.View())
	}
	_ = fx
}

func loanFixture(t *testing.T, mutate ...func(*app.Config)) screens.Screen {
	t.Helper()
	fx := screentest.New(t, mutate...)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	fx.Account(t, app.AddAccountRequest{Name: "Savings", Kind: "savings", Currency: "EUR", OpeningBalance: "50", OpenedOn: "2026-01-01"})
	fx.Account(t, app.AddAccountRequest{Name: "Mortgage", Kind: "loan", Currency: "EUR", OpeningBalance: "-300", OpenedOn: "2026-01-01"})
	scr := screens.Screen(accounts.New(fx.Service, domain.LocaleENUS, theme.Default()))
	scr.SetSize(100, 30)
	return run(t, scr, scr.Init())
}

func TestAccountsSplitSectionsAndTotals(t *testing.T) {
	view := loanFixture(t).View()
	for _, want := range []string{"Loans & mortgages", "Currency", "Total 150.00 EUR", "Total -300.00 EUR"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in:\n%s", want, view)
		}
	}
	if strings.Index(view, "Mortgage") < strings.Index(view, "Loans & mortgages") {
		t.Fatalf("loan listed outside its section:\n%s", view)
	}
}

func TestAccountsLoansHiddenWhenEmpty(t *testing.T) {
	fx, scr := newFixture(t)
	fx.Account(t, app.AddAccountRequest{Name: "Checking", Kind: "checking", Currency: "EUR", OpeningBalance: "100", OpenedOn: "2026-01-01"})
	scr = run(t, scr, scr.Init())
	scr, _ = sendKey(scr, tea.KeyTab)
	view := scr.View()
	if strings.Contains(view, "Loans & mortgages") || !strings.Contains(view, "Total 100.00 EUR") {
		t.Fatalf("unexpected view:\n%s", view)
	}
}

func TestAccountsTotalNotAvailableWithoutBase(t *testing.T) {
	scr := loanFixture(t, func(c *app.Config) { c.BaseCurrency = domain.Currency{} })
	if got := strings.Count(scr.View(), "Total n/a"); got != 2 {
		t.Fatalf("want two n/a totals, got %d:\n%s", got, scr.View())
	}
}

func TestAccountsTabTargetsFocusedRow(t *testing.T) {
	scr := loanFixture(t)
	scr, cmd := sendKey(scr, tea.KeyEnter)
	scr = run(t, scr, cmd)
	if !strings.Contains(scr.View(), "Movements — Checking") {
		t.Fatalf("expected Checking detail:\n%s", scr.View())
	}
	scr, _ = sendKey(scr, tea.KeyEsc)

	scr, _ = sendKey(scr, tea.KeyTab)
	scr, _ = sendRunes(scr, "d")
	if !strings.Contains(scr.View(), `Archive "Mortgage"?`) {
		t.Fatalf("expected archive confirm for Mortgage:\n%s", scr.View())
	}
	scr, _ = sendRunes(scr, "n")
	scr, _ = sendRunes(scr, "r")
	if !strings.Contains(scr.View(), "Account: Mortgage") {
		t.Fatalf("expected reconcile for Mortgage:\n%s", scr.View())
	}
	scr, _ = sendKey(scr, tea.KeyEsc)

	scr, _ = sendKey(scr, tea.KeyTab)
	scr, _ = sendRunes(scr, "d")
	if !strings.Contains(scr.View(), `Archive "Checking"?`) {
		t.Fatalf("expected focus back on accounts:\n%s", scr.View())
	}
}
