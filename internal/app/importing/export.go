package importing

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/pkg/fuiproto"
)

// ExportFormat is the format of a transaction export.
type ExportFormat string

// Export formats.
const (
	FormatCSV  ExportFormat = "csv"
	FormatJSON ExportFormat = "json"
	FormatFUI  ExportFormat = "fui"
)

// exportVersion is written in the meta record of a FUI export.
const exportVersion = "0.1.0"

// noDescription replaces an empty description in a FUI export, where it is mandatory.
const noDescription = "-"

// ExportRequest selects the transactions to export with the same filter as `tx list`
// (already resolved to IDs by the caller).
type ExportRequest struct {
	Filter domain.TxFilter
	Format ExportFormat
}

// Export writes the matching transactions, oldest first, to w and returns how many it wrote.
// CSV is RFC 4180 with a header and dot decimals; JSON is an array; FUI is the fui/1 stream
// that `import` reads back.
func (s *Service) Export(ctx context.Context, req ExportRequest, w io.Writer) (int, error) {
	var data exportData
	err := s.store.Read(ctx, func(r app.Repos) error {
		var err error
		data, err = s.loadExport(ctx, r, req.Filter)
		return err
	})
	if err != nil {
		return 0, err
	}
	switch req.Format {
	case FormatCSV:
		err = data.writeCSV(w)
	case FormatJSON:
		err = data.writeJSON(w)
	case FormatFUI:
		err = data.writeFUI(w)
	default:
		return 0, newError(domain.ErrInvalidValue, map[string]any{"field": "format"}, "unknown export format %q", req.Format)
	}
	if err != nil {
		return 0, err
	}
	return len(data.txs), nil
}

type exportData struct {
	txs        []domain.Transaction // oldest first
	accounts   map[domain.AccountID]domain.Account
	cats       map[domain.CategoryID]domain.Category
	payees     map[domain.PayeeID]domain.Payee
	splits     map[domain.TransactionID][]domain.Split
	tags       map[domain.TransactionID][]domain.Tag
	securities map[domain.SecurityID]domain.Security
	secOps     []domain.SecurityOp
	loans      []exportLoan
	balances   map[domain.AccountID]domain.Money // final balance of the accounts involved
	balDate    domain.Date
}

func (s *Service) loadExport(ctx context.Context, r app.Repos, f domain.TxFilter) (exportData, error) {
	d := exportData{
		accounts: map[domain.AccountID]domain.Account{}, cats: map[domain.CategoryID]domain.Category{},
		payees: map[domain.PayeeID]domain.Payee{}, splits: map[domain.TransactionID][]domain.Split{}, tags: map[domain.TransactionID][]domain.Tag{},
		securities: map[domain.SecurityID]domain.Security{},
		balances:   map[domain.AccountID]domain.Money{}, balDate: f.To(),
	}
	if err := d.loadLookups(ctx, r); err != nil {
		return d, err
	}
	var err error
	if d.txs, err = r.Transactions().List(ctx, f, nil, 0); err != nil {
		return d, fmt.Errorf("list transactions: %w", err)
	}
	if err := d.loadSplits(ctx, r); err != nil {
		return d, err
	}
	if err := d.loadTags(ctx, r); err != nil {
		return d, err
	}
	if err := d.loadSecurityOps(ctx, r); err != nil {
		return d, err
	}
	if err := d.loadLoans(ctx, r, f); err != nil {
		return d, err
	}
	if d.balDate.IsZero() {
		if d.balDate, err = domain.FromTime(s.clock.Now()); err != nil {
			return d, fmt.Errorf("today: %w", err)
		}
	}
	if err := d.loadBalances(ctx, r); err != nil {
		return d, err
	}
	return d, nil
}

// loadSecurityOps fetches securities and their operations.
func (d *exportData) loadSecurityOps(ctx context.Context, r app.Repos) error {
	all, err := r.Securities().List(ctx)
	if err != nil {
		return fmt.Errorf("list securities: %w", err)
	}
	for _, sec := range all {
		d.securities[sec.ID] = sec
		ops, err := r.Securities().ListOpsBySecurity(ctx, sec.ID, domain.Date{}, domain.Date{})
		if err != nil {
			return fmt.Errorf("list security operations for %q: %w", sec.Name, err)
		}
		d.secOps = append(d.secOps, ops...)
	}
	slices.SortStableFunc(d.secOps, func(a, b domain.SecurityOp) int {
		if diff := a.Date.Cmp(b.Date); diff != 0 {
			return diff
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return nil
}

// loadLookups loads the accounts, categories and payees referenced by the archive.
func (d *exportData) loadLookups(ctx context.Context, r app.Repos) error {
	accts, err := r.Accounts().List(ctx)
	if err != nil {
		return fmt.Errorf("list accounts: %w", err)
	}
	for _, a := range accts {
		d.accounts[a.ID] = a
	}
	cats, err := r.Categories().List(ctx)
	if err != nil {
		return fmt.Errorf("list categories: %w", err)
	}
	for _, c := range cats {
		d.cats[c.ID] = c
	}
	payees, err := r.Payees().List(ctx)
	if err != nil {
		return fmt.Errorf("list payees: %w", err)
	}
	for _, p := range payees {
		d.payees[p.ID] = p
	}
	return nil
}

// loadSplits fetches the split rows of every exported transaction.
func (d *exportData) loadSplits(ctx context.Context, r app.Repos) error {
	for _, t := range d.txs {
		rows, err := r.Splits().SplitsOf(ctx, t.ID)
		if err != nil {
			return fmt.Errorf("splits of transaction %d: %w", t.ID, err)
		}
		if len(rows) > 0 {
			d.splits[t.ID] = rows
		}
	}
	return nil
}

// loadTags fetches the tags of every exported transaction.
func (d *exportData) loadTags(ctx context.Context, r app.Repos) error {
	for _, t := range d.txs {
		tags, err := r.Tags().TagsOf(ctx, t.ID)
		if err != nil {
			return fmt.Errorf("tags of transaction %d: %w", t.ID, err)
		}
		if len(tags) > 0 {
			d.tags[t.ID] = tags
		}
	}
	return nil
}

// loadBalances computes the balance at balDate of every account with an exported transaction.
func (d *exportData) loadBalances(ctx context.Context, r app.Repos) error {
	for _, t := range d.txs {
		if _, done := d.balances[t.AccountID]; done {
			continue
		}
		a := d.accounts[t.AccountID]
		sum, err := r.Transactions().SumUpTo(ctx, a.ID, d.balDate)
		if err != nil {
			return fmt.Errorf("balance of %q: %w", a.Name, err)
		}
		if d.balances[a.ID], err = domain.NewMoney(a.OpeningBalance.Minor()+sum, a.Currency); err != nil {
			return fmt.Errorf("balance of %q: %w", a.Name, err)
		}
	}
	return nil
}

func (d exportData) category(t domain.Transaction) string { return d.cats[t.CategoryID].Name }

// payee returns the name of the transaction's payee, or "" when it has none.
func (d exportData) payee(t domain.Transaction) string { return d.payees[t.PayeeID].Name }

// tagNames returns the names of the transaction's tags, ordered by tag ID, or nil when it has none.
func (d exportData) tagNames(t domain.Transaction) []string {
	tags := d.tags[t.ID]
	if len(tags) == 0 {
		return nil
	}
	names := make([]string, len(tags))
	for i, tg := range tags {
		names[i] = tg.Name
	}
	return names
}

func (d exportData) writeCSV(w io.Writer) error {
	rows := [][]string{{
		"id", "date", "account", "amount", "currency", "description", "category", "status", "kind", "notes", "external_id",
		"payee", "tags",
	}}
	for _, t := range d.txs {
		rows = append(rows, []string{
			strconv.FormatInt(int64(t.ID), 10), t.Date.String(), d.accounts[t.AccountID].Name,
			domain.FormatMachine(t.Amount), t.Amount.Currency().Code(), t.Description, d.category(t),
			string(t.Status), string(t.Kind), t.Notes, t.ExternalID,
			d.payee(t), strings.Join(d.tagNames(t), ";"),
		})
	}
	return writeCSVRows(w, rows)
}

// writeCSVRows writes RFC 4180 records (CRLF line ends, quoting where needed).
func writeCSVRows(w io.Writer, rows [][]string) error {
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	if err := cw.WriteAll(rows); err != nil {
		return fmt.Errorf("write csv: %w", err)
	}
	return nil
}

type jsonTx struct {
	ID          int64    `json:"id"`
	Date        string   `json:"date"`
	Account     string   `json:"account"`
	Amount      int64    `json:"amount"` // minor units, like `tx list --json`
	Currency    string   `json:"currency"`
	Description string   `json:"description"`
	Category    string   `json:"category,omitempty"`
	Payee       string   `json:"payee,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Status      string   `json:"status"`
	Kind        string   `json:"kind"`
	Notes       string   `json:"notes,omitempty"`
	ExternalID  string   `json:"external_id,omitempty"`
	Transfer    int64    `json:"transfer_group,omitempty"`
}

func (d exportData) writeJSON(w io.Writer) error {
	out := make([]jsonTx, len(d.txs))
	for i, t := range d.txs {
		out[i] = jsonTx{
			ID: int64(t.ID), Date: t.Date.String(), Account: d.accounts[t.AccountID].Name,
			Amount: t.Amount.Minor(), Currency: t.Amount.Currency().Code(),
			Description: t.Description, Category: d.category(t), Payee: d.payee(t), Tags: d.tagNames(t), Status: string(t.Status), Kind: string(t.Kind),
			Notes: t.Notes, ExternalID: t.ExternalID, Transfer: int64(t.TransferGroupID),
		}
	}
	return encodeJSON(w, out)
}

func encodeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("write json: %w", err)
	}
	return nil
}

// accountRef is the ref of an account in a FUI export: its name, which is unique, so that
// importing the file back into the same archive finds the account without asking.
func accountRef(a domain.Account) string { return a.Name }

func protoKind(k domain.AccountKind) fuiproto.AccountKind {
	if k == domain.AccountCreditCard {
		return fuiproto.AccountKindCard
	}
	return fuiproto.AccountKind(k)
}

func protoSecurityKind(k domain.SecurityKind) fuiproto.SecurityKind {
	return fuiproto.SecurityKind(k)
}

func protoSecurityOpKind(k domain.SecurityOpKind) fuiproto.SecurityOpKind {
	return fuiproto.SecurityOpKind(k)
}

func (d exportData) writeFUI(w io.Writer) error {
	recs := []fuiproto.Record{{
		Type: fuiproto.RecordTypeMeta,
		Meta: &fuiproto.MetaRecord{Protocol: fuiproto.ProtocolFUI1, Connector: "fui", Version: exportVersion},
	}}
	var involved []domain.Account
	for _, t := range d.txs {
		if _, ok := d.balances[t.AccountID]; ok && !slices.ContainsFunc(involved, func(a domain.Account) bool { return a.ID == t.AccountID }) {
			involved = append(involved, d.accounts[t.AccountID])
		}
	}
	for _, op := range d.secOps {
		if !slices.ContainsFunc(involved, func(a domain.Account) bool { return a.ID == op.Account }) {
			involved = append(involved, d.accounts[op.Account])
		}
	}
	written := slices.Clone(involved)
	for _, a := range d.loanAccounts() {
		if !slices.ContainsFunc(written, func(w domain.Account) bool { return w.ID == a.ID }) {
			written = append(written, a)
		}
	}
	for _, a := range written {
		recs = append(recs, fuiproto.Record{Type: fuiproto.RecordTypeAccount, Account: &fuiproto.AccountRecord{
			Ref: accountRef(a), Name: a.Name, Currency: a.Currency.Code(), Kind: protoKind(a.Kind), IBAN: a.IBAN,
		}})
	}
	recs = append(recs, d.loanRecords()...)
	for _, t := range d.txs {
		recs = append(recs, fuiproto.Record{Type: fuiproto.RecordTypeTransaction, Transaction: d.fuiTx(t)})
	}
	for _, op := range d.secOps {
		recs = append(recs, fuiproto.Record{Type: fuiproto.RecordTypeSecurityOp, SecurityOp: d.fuiSecurityOp(op)})
	}
	for _, a := range involved {
		bal, ok := d.balances[a.ID]
		if !ok {
			continue
		}
		recs = append(recs, fuiproto.Record{Type: fuiproto.RecordTypeBalance, Balance: &fuiproto.BalanceRecord{
			Account: accountRef(a), Date: d.balDate.String(), Amount: bal.Minor(),
		}})
	}
	recs = append(recs, fuiproto.Record{Type: fuiproto.RecordTypeEnd, End: &fuiproto.EndRecord{Transactions: len(d.txs)}})
	if err := fuiproto.EncodeSliceJSONL(w, recs); err != nil {
		return fmt.Errorf("write fui stream: %w", err)
	}
	return nil
}

func (d exportData) fuiSecurityOp(op domain.SecurityOp) *fuiproto.SecurityOpRecord {
	sec := d.securities[op.Security]
	rec := &fuiproto.SecurityOpRecord{
		Account:   accountRef(d.accounts[op.Account]),
		Date:      op.Date.String(),
		Kind:      protoSecurityOpKind(op.Kind),
		Quantity:  op.Quantity.Units(),
		UnitPrice: op.UnitPrice.Minor(),
		Fees:      op.Fees.Minor(),
		Security: fuiproto.SecurityMeta{
			Name:          sec.Name,
			Ticker:        sec.Ticker,
			ISIN:          sec.ISIN,
			Kind:          protoSecurityKind(sec.Kind),
			Currency:      sec.Currency.Code(),
			QuantityScale: sec.QuantityScale,
		},
	}
	if op.CashTx != 0 {
		for _, tx := range d.txs {
			if tx.ID == op.CashTx {
				rec.CashTx = d.fuiTx(tx).ID
				break
			}
		}
	}
	return rec
}

// fuiTx converts a transaction keeping its external id, or giving it fui-<id>; reconciled
// movements are exported as booked.
func (d exportData) fuiTx(t domain.Transaction) *fuiproto.TransactionRecord {
	rec := &fuiproto.TransactionRecord{
		Account: accountRef(d.accounts[t.AccountID]), ID: t.ExternalID, Date: t.Date.String(),
		Amount: t.Amount.Minor(), Currency: t.Amount.Currency().Code(), Description: orDefault(t.Description, noDescription),
		Status: fuiproto.TransactionStatus(t.Status), Kind: fuiproto.TransactionKind(t.Kind),
		Category: d.category(t), Notes: t.Notes, Payee: d.payee(t), Tags: d.tagNames(t),
	}
	if t.Original != nil {
		rec.Original = &fuiproto.OriginalAmount{Amount: t.Original.Minor(), Currency: t.Original.Currency().Code()}
	}
	rec.Raw = parseRaw(t.Raw)
	rec.CategoryHint = t.CategoryHint
	rec.CounterpartyIBAN = t.CounterpartyIBAN
	if rec.ID == "" {
		rec.ID = "fui-" + strconv.FormatInt(int64(t.ID), 10)
	}
	if t.Status == domain.StatusReconciled {
		rec.Status = fuiproto.TransactionStatusBooked
	}
	if !t.OperationDate.IsZero() {
		rec.OperationDate = t.OperationDate.String()
	}
	if !t.ValueDate.IsZero() {
		rec.ValueDate = t.ValueDate.String()
	}
	if t.TransferGroupID != 0 {
		rec.Transfer = "fui-t" + strconv.FormatInt(int64(t.TransferGroupID), 10)
	}
	splits := d.splits[t.ID]
	if len(splits) > 0 {
		rec.Splits = make([]fuiproto.TransactionSplit, len(splits))
		for i, split := range splits {
			rec.Splits[i] = fuiproto.TransactionSplit{
				Category: d.cats[split.Category].Name,
				Amount:   split.Amount.Minor(),
				Note:     split.Note,
			}
		}
	}
	return rec
}
