package importing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/lending"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// ImportResult reports what ApplyImport wrote. Batch is the zero value when nothing was imported.
type ImportResult struct {
	Batch        app.ImportBatch
	Transactions int
	Accounts     int
	Securities   int
	SecurityOps  int
	Loans        int // loans created
	LoanVersions int // loan schedule versions stored
	Categories   int
	Payees       int
	Tags         int
	Transfers    int
	// RecurrencesConfirmed counts the rows that booked a pending transaction a recurrence
	// created instead of inserting a new one (see recur.go); included in Transactions too.
	RecurrencesConfirmed int
	// InstallmentsConfirmed counts the rows that booked a pending loan installment and split it
	// into principal transfer and interest (see recur.go); included in Transactions too.
	InstallmentsConfirmed int
	BackupPath            string
	// Warnings lists what the apply skipped, e.g. records of modules left disabled.
	Warnings []RowWarning
	// Errors lists the records of the source the plan could not import, which the apply left out.
	Errors []RowError
}

// ApplyOptions tunes ApplyImportWith.
type ApplyOptions struct {
	// AcceptTransfers accepts every transfer proposal of the plan.
	AcceptTransfers bool
	// EnableModules are enabled through the module use case before the import writes, so that
	// the records of those modules are imported; the records of any other disabled module are
	// skipped with a warning. Needs ModuleWriter.
	EnableModules []module.ID
	// Modules is the set enabled now; the zero value is none.
	Modules module.Set
	// ModuleWriter persists the enabled modules; the previous set is restored if the import fails.
	ModuleWriter app.ModuleConfigWriter
}

// ApplyImport is step 8: a backup (reason "import"), then one transaction that creates the new
// accounts and categories, the import batch and the included rows. A plan with unmapped
// accounts cannot be applied, and one with no included row writes nothing.
func (s *Service) ApplyImport(ctx context.Context, p ImportPlan) (ImportResult, error) {
	return s.ApplyImportWith(ctx, p, ApplyOptions{})
}

// ApplyImportWith is ApplyImport with the user's choices on transfer proposals and on the
// records of disabled modules.
func (s *Service) ApplyImportWith(ctx context.Context, p ImportPlan, opts ApplyOptions) (ImportResult, error) {
	if len(p.Unmapped) > 0 {
		refs := make([]string, len(p.Unmapped))
		for i, u := range p.Unmapped {
			refs[i] = u.Ref
		}
		return ImportResult{}, newError(ErrUnmappedAccounts, map[string]any{"refs": refs},
			"accounts not mapped: %s", strings.Join(refs, ", "))
	}
	if opts.AcceptTransfers {
		p.Transfers = slices.Clone(p.Transfers)
		for i := range p.Transfers {
			p.Transfers[i].Accept = true
		}
	}
	enable, err := s.planModules(ctx, opts)
	if err != nil {
		return ImportResult{}, err
	}
	if p.Counts().Included == 0 && !p.hasLoanWrites(opts.EnableModules) {
		return ImportResult{Errors: p.Errors, Warnings: append(slices.Clone(p.LoanWarnings), loanWarnings(p.ModuleRecords, opts.EnableModules)...)}, nil
	}
	path, err := s.backup.Backup(ctx, app.BackupReasonImport)
	if err != nil {
		return ImportResult{}, fmt.Errorf("backup before import: %w", err)
	}
	res := ImportResult{BackupPath: path, Errors: p.Errors}
	if len(enable.Added) > 0 {
		if err := app.New(s.store, s.clock, s.backup, app.Config{}).ApplyEnableModule(ctx, opts.ModuleWriter, enable); err != nil {
			return ImportResult{}, fmt.Errorf("enable modules: %w", err)
		}
	}
	err = s.store.WithTx(ctx, func(r app.Repos) error {
		w := &writer{
			r: r, p: p, now: s.clock.Now().UTC(), enabled: opts.EnableModules,
			ids: map[string]domain.AccountID{}, cats: map[string]domain.CategoryID{},
			payees: map[string]domain.PayeeID{}, tags: map[string]domain.TagID{},
			sec: map[domain.SecurityID]domain.SecurityID{}, cash: map[string]domain.TransactionID{},
		}
		return w.run(ctx, &res)
	})
	if err != nil {
		err = fmt.Errorf("apply import: %w", err)
		if len(enable.Added) > 0 {
			// The configuration is not part of the database transaction: undo it by hand.
			if rb := opts.ModuleWriter.SetModulesEnabled(ctx, enable.Before.IDs()); rb != nil {
				err = errors.Join(err, fmt.Errorf("restore modules.enabled: %w", rb))
			}
		}
		return ImportResult{}, err
	}
	res.Warnings = append(res.Warnings, p.LoanWarnings...)
	res.Warnings = append(res.Warnings, loanWarnings(p.ModuleRecords, opts.EnableModules)...)
	return res, nil
}

// loanWarnings reports the loan records skipped because the loans module stays off; security
// operations warn row by row.
func loanWarnings(records []ModuleRecords, enabled []module.ID) []RowWarning {
	var out []RowWarning
	for _, m := range records {
		if m.Module != module.Loans || slices.Contains(enabled, m.Module) {
			continue
		}
		for _, line := range m.Lines {
			out = append(out, RowWarning{Line: line, Message: fmt.Sprintf("record of module %s not imported", m.Module)})
		}
	}
	return out
}

// planModules plans enabling opts.EnableModules together, validating them before anything is
// written. The returned plan adds nothing when no module has to be enabled.
func (s *Service) planModules(ctx context.Context, opts ApplyOptions) (app.EnableModulePlan, error) {
	uc := app.New(s.store, s.clock, s.backup, app.Config{})
	plan := app.EnableModulePlan{Before: opts.Modules, After: opts.Modules}
	for _, id := range opts.EnableModules {
		next, err := uc.PlanEnableModule(ctx, plan.After, id)
		if err != nil {
			return app.EnableModulePlan{}, fmt.Errorf("enable module %q: %w", id, err)
		}
		plan.After, plan.Added = next.After, append(plan.Added, next.Added...)
	}
	if len(plan.Added) > 0 && opts.ModuleWriter == nil {
		return app.EnableModulePlan{}, errors.New("enable modules: module config writer is required")
	}
	return plan, nil
}

// writer performs the writes of one ApplyImport inside its transaction.
type writer struct {
	enabled []module.ID // modules the import enables, for the gated security operations
	r       app.Repos
	p       ImportPlan
	now     time.Time
	ids     map[string]domain.AccountID // created accounts by ref
	cats    map[string]domain.CategoryID
	payees  map[string]domain.PayeeID // by NormalizePayee of the name or an alias
	tags    map[string]domain.TagID   // by Tag.Key
	txs     []domain.Transaction      // prepared transaction of every included row, by row index
	splits  [][]domain.Split          // prepared split rows of every included row, by row index
	rowTags [][]domain.TagID          // tag IDs to set on each included row, by row index
	sec     map[domain.SecurityID]domain.SecurityID
	cash    map[string]domain.TransactionID
}

func (w *writer) run(ctx context.Context, res *ImportResult) error {
	if err := w.accounts(ctx, res); err != nil {
		return err
	}
	batch, err := w.r.Imports().InsertBatch(ctx, app.ImportBatch{
		Connector: w.p.Connector, Source: w.p.Source, SourceSHA256: w.p.SourceSHA256, ImportedAt: w.now,
	})
	if err != nil {
		return fmt.Errorf("create import batch: %w", err)
	}
	res.Batch = batch
	if err := w.prepare(ctx, batch.ID, res); err != nil {
		return err
	}
	if err := w.link(ctx, res); err != nil {
		return err
	}
	if err := w.loans(ctx, res); err != nil {
		return err
	}
	if err := w.importTransactions(ctx, res); err != nil {
		return err
	}
	if err := w.securities(ctx, res); err != nil {
		return err
	}
	return w.securityOps(ctx, batch.ID, res)
}

func (w *writer) importTransactions(ctx context.Context, res *ImportResult) error {
	for i, row := range w.p.Rows {
		if !row.Include {
			continue
		}
		var t domain.Transaction
		var err error
		if row.ConfirmsPending != 0 {
			if t, err = w.confirm(ctx, row, i); err != nil {
				return fmt.Errorf("confirm pending transaction of line %d: %w", row.Line, err)
			}
			res.RecurrencesConfirmed++
			if row.ConfirmsInstallment {
				plan, err := lending.ConfirmWithin(ctx, w.r, t.ID)
				if err != nil {
					return fmt.Errorf("confirm loan installment of line %d: %w", row.Line, err)
				}
				for _, msg := range plan.Warnings {
					res.Warnings = append(res.Warnings, RowWarning{Line: row.Line, Message: msg})
				}
				res.InstallmentsConfirmed++
			}
		} else if t, err = w.r.Transactions().Insert(ctx, w.txs[i]); err != nil {
			return fmt.Errorf("create transaction of line %d: %w", row.Line, err)
		}
		if rows := w.splits[i]; len(rows) > 0 {
			if err := w.r.Splits().ReplaceSplits(ctx, t.ID, rows); err != nil {
				return fmt.Errorf("create splits of line %d: %w", row.Line, err)
			}
		}
		if ids := w.rowTags[i]; len(ids) > 0 {
			if err := w.r.Tags().SetTags(ctx, t.ID, ids); err != nil {
				return fmt.Errorf("set tags of line %d: %w", row.Line, err)
			}
		}
		if row.Tx.ExternalID != "" {
			if _, seen := w.cash[row.Tx.ExternalID]; !seen {
				w.cash[row.Tx.ExternalID] = t.ID
			}
		}
		res.Transactions++
	}
	return nil
}

func (w *writer) securities(ctx context.Context, res *ImportResult) error {
	// A security only wanted by operations of a module left disabled is not created.
	gated, other := map[domain.SecurityID]bool{}, map[domain.SecurityID]bool{}
	for _, row := range w.p.SecurityOps {
		if row.Module != "" && !slices.Contains(w.enabled, row.Module) {
			gated[row.Security.ID] = true
		} else {
			other[row.Security.ID] = true
		}
	}
	for _, sec := range w.p.NewSecurities {
		if gated[sec.ID] && !other[sec.ID] {
			continue
		}
		inserted, err := w.r.Securities().Insert(ctx, sec)
		if err != nil {
			return fmt.Errorf("create security %q: %w", sec.Name, err)
		}
		w.sec[sec.ID] = inserted.ID
		res.Securities++
	}
	return nil
}

func (w *writer) securityOps(ctx context.Context, batch domain.ImportBatchID, res *ImportResult) error {
	for _, row := range w.p.SecurityOps {
		if !row.Include {
			continue
		}
		if row.Module != "" && !slices.Contains(w.enabled, row.Module) {
			res.Warnings = append(res.Warnings, RowWarning{
				Line: row.Line, Message: fmt.Sprintf("security_op skipped: module %s is not enabled", row.Module),
			})
			continue
		}
		op := row.Op
		op.ImportBatchID = batch
		if op.Account < 0 {
			op.Account = w.ids[row.AccountRef]
		}
		if mapped, ok := w.sec[row.Security.ID]; ok {
			op.Security = mapped
		} else {
			op.Security = row.Security.ID
		}
		if row.CashTx != "" {
			id, ok := w.cash[row.CashTx]
			if !ok {
				return fmt.Errorf("security_op line %d cash_tx %q not found", row.Line, row.CashTx)
			}
			op.CashTx = id
		}
		if _, err := w.r.Securities().InsertOp(ctx, op); err != nil {
			return fmt.Errorf("create security_op of line %d: %w", row.Line, err)
		}
		res.SecurityOps++
	}
	return nil
}

// confirm books the pending transaction row.ConfirmsPending: it keeps that transaction's ID,
// recurrence link and due date, but otherwise takes the values the import prepared for it (date,
// amount, description, category, import batch link).
func (w *writer) confirm(ctx context.Context, row Row, i int) (domain.Transaction, error) {
	pending, err := w.r.Transactions().Get(ctx, row.ConfirmsPending)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get pending transaction %d: %w", row.ConfirmsPending, err)
	}
	t := w.txs[i]
	t.ID, t.RecurrenceID, t.DueDate = pending.ID, pending.RecurrenceID, pending.DueDate
	if err := w.r.Transactions().Update(ctx, t); err != nil {
		return domain.Transaction{}, fmt.Errorf("update transaction %d: %w", t.ID, err)
	}
	return t, nil
}

// accounts creates the new accounts and saves the ref associations.
func (w *writer) accounts(ctx context.Context, res *ImportResult) error {
	for _, na := range w.p.NewAccounts {
		a, err := w.r.Accounts().Insert(ctx, na.Account)
		if err != nil {
			return fmt.Errorf("create account %q: %w", na.Account.Name, err)
		}
		w.ids[na.Ref] = a.ID
		if err := w.r.Imports().SetAccountRef(ctx, w.p.Connector, na.Ref, a.ID); err != nil {
			return fmt.Errorf("bind %q: %w", na.Ref, err)
		}
		res.Accounts++
	}
	for _, b := range w.p.Bindings {
		if err := w.r.Imports().SetAccountRef(ctx, w.p.Connector, b.Ref, b.AccountID); err != nil {
			return fmt.Errorf("bind %q: %w", b.Ref, err)
		}
	}
	return nil
}

// loadLookups indexes the existing categories, payees and tags by name, so that prepare can
// tell a row's category/payee/tags apart from one still to be created.
func (w *writer) loadLookups(ctx context.Context) error {
	cats, err := w.r.Categories().List(ctx)
	if err != nil {
		return fmt.Errorf("list categories: %w", err)
	}
	for _, c := range cats {
		w.cats[strings.ToLower(c.Name)] = c.ID
	}
	payees, err := w.r.Payees().List(ctx)
	if err != nil {
		return fmt.Errorf("list payees: %w", err)
	}
	for _, p := range payees {
		w.payees[domain.NormalizePayee(p.Name)] = p.ID
		for _, a := range p.Aliases {
			w.payees[domain.NormalizePayee(a)] = p.ID
		}
	}
	tags, err := w.r.Tags().List(ctx)
	if err != nil {
		return fmt.Errorf("list tags: %w", err)
	}
	for _, t := range tags {
		w.tags[t.Key()] = t.ID
	}
	return nil
}

// prepare builds the transaction of each included row: real account, category, payee, tags,
// batch, fingerprint.
func (w *writer) prepare(ctx context.Context, batch domain.ImportBatchID, res *ImportResult) error {
	if err := w.loadLookups(ctx); err != nil {
		return err
	}
	w.txs = make([]domain.Transaction, len(w.p.Rows))
	w.splits = make([][]domain.Split, len(w.p.Rows))
	w.rowTags = make([][]domain.TagID, len(w.p.Rows))
	for i, row := range w.p.Rows {
		if !row.Include {
			continue
		}
		tx := row.Tx
		tx.ID, tx.ImportBatchID = 0, batch
		if tx.AccountID < 0 {
			tx.AccountID = w.ids[row.AccountRef]
		}
		var err error
		if tx.CategoryID, err = w.category(ctx, row, res); err != nil {
			return err
		}
		if tx.PayeeID == 0 {
			if tx.PayeeID, err = w.payee(ctx, row, res); err != nil {
				return err
			}
		}
		if w.splits[i], err = w.splitsFor(ctx, row, tx.Amount.Currency(), res); err != nil {
			return err
		}
		if w.rowTags[i], err = w.tagsFor(ctx, row, res); err != nil {
			return err
		}
		if tx.Fingerprint, err = domain.Fingerprint(tx.AccountID, tx.Date, tx.Amount, tx.Description); err != nil {
			return fmt.Errorf("fingerprint of line %d: %w", row.Line, err)
		}
		w.txs[i] = tx
	}
	return nil
}

// category returns the ID of the row's category, creating it on first use.
func (w *writer) category(ctx context.Context, row Row, res *ImportResult) (domain.CategoryID, error) {
	if row.Category == "" {
		return 0, nil
	}
	key := strings.ToLower(row.Category)
	if id, ok := w.cats[key]; ok {
		return id, nil
	}
	c, err := domain.NewCategory(row.Category, kindFor(row.Tx))
	if err != nil {
		return 0, fmt.Errorf("category of line %d: %w", row.Line, err)
	}
	for _, planned := range w.p.NewCategories {
		if strings.EqualFold(planned.Name, row.Category) {
			c = planned
		}
	}
	c, err = w.r.Categories().Insert(ctx, c)
	if err != nil {
		return 0, fmt.Errorf("create category %q: %w", c.Name, err)
	}
	w.cats[key] = c.ID
	res.Categories++
	return c.ID, nil
}

func (w *writer) splitCategory(ctx context.Context, row Row, name string, res *ImportResult) (domain.CategoryID, error) {
	if name == "" {
		return 0, nil
	}
	key := strings.ToLower(name)
	if id, ok := w.cats[key]; ok {
		return id, nil
	}
	c, err := domain.NewCategory(name, kindFor(row.Tx))
	if err != nil {
		return 0, fmt.Errorf("split category of line %d: %w", row.Line, err)
	}
	for _, planned := range w.p.NewCategories {
		if strings.EqualFold(planned.Name, name) {
			c = planned
		}
	}
	c, err = w.r.Categories().Insert(ctx, c)
	if err != nil {
		return 0, fmt.Errorf("create category %q: %w", c.Name, err)
	}
	w.cats[key] = c.ID
	res.Categories++
	return c.ID, nil
}

// payee returns the ID of the row's payee, creating it on first use. It returns 0 unchanged
// when the row names no payee, leaving a payee the rules may already have set.
func (w *writer) payee(ctx context.Context, row Row, res *ImportResult) (domain.PayeeID, error) {
	if row.Payee == "" {
		return 0, nil
	}
	key := domain.NormalizePayee(row.Payee)
	if id, ok := w.payees[key]; ok {
		return id, nil
	}
	p, err := domain.NewPayee(row.Payee)
	if err != nil {
		return 0, fmt.Errorf("payee of line %d: %w", row.Line, err)
	}
	p, err = w.r.Payees().Insert(ctx, p)
	if err != nil {
		return 0, fmt.Errorf("create payee %q: %w", p.Name, err)
	}
	w.payees[key] = p.ID
	res.Payees++
	return p.ID, nil
}

// tagsFor returns the IDs to set on the row: what the rules matched plus the row's named tags,
// creating the ones not in the archive yet.
func (w *writer) tagsFor(ctx context.Context, row Row, res *ImportResult) ([]domain.TagID, error) {
	ids := append([]domain.TagID(nil), row.Rules.TagIDs...)
	seen := make(map[domain.TagID]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for _, name := range row.Tags {
		key := strings.ToLower(name)
		id, ok := w.tags[key]
		if !ok {
			t, err := domain.NewTag(name)
			if err != nil {
				return nil, fmt.Errorf("tag of line %d: %w", row.Line, err)
			}
			if t, err = w.r.Tags().Insert(ctx, t); err != nil {
				return nil, fmt.Errorf("create tag %q: %w", t.Name, err)
			}
			w.tags[key], id = t.ID, t.ID
			res.Tags++
		}
		if !seen[id] {
			seen[id], ids = true, append(ids, id)
		}
	}
	return ids, nil
}

func (w *writer) splitsFor(ctx context.Context, row Row, cur domain.Currency, res *ImportResult) ([]domain.Split, error) {
	if len(row.Splits) == 0 {
		return nil, nil
	}
	out := make([]domain.Split, len(row.Splits))
	for i, split := range row.Splits {
		catID, err := w.splitCategory(ctx, row, split.Category, res)
		if err != nil {
			return nil, err
		}
		amt, err := domain.NewMoney(split.Amount, cur)
		if err != nil {
			return nil, fmt.Errorf("split amount of line %d row %d: %w", row.Line, i, err)
		}
		out[i] = domain.Split{Category: catID, Amount: amt, Note: split.Note}
	}
	if err := domain.ValidateSplits(row.Tx.Amount, out); err != nil {
		return nil, fmt.Errorf("splits of line %d: %w", row.Line, err)
	}
	return out, nil
}

// link creates the transfer groups: the legs that share a label, then the accepted proposals.
func (w *writer) link(ctx context.Context, res *ImportResult) error {
	keep := func(i int) bool { return w.p.Rows[i].Include }
	for _, p := range labelledPairs(w.p.Rows, keep) {
		g, err := newGroup(w.txs[p.out], w.txs[p.in])
		if err != nil {
			continue // reported in the plan; both legs are imported unlinked
		}
		id, err := w.insertGroup(ctx, g, res)
		if err != nil {
			return err
		}
		w.txs[p.out].TransferGroupID, w.txs[p.in].TransferGroupID = id, id
	}
	for _, pr := range w.p.Transfers {
		if !pr.Accept {
			continue
		}
		if err := w.accept(ctx, pr, res); err != nil {
			return fmt.Errorf("transfer proposal for row %d: %w", pr.Row, err)
		}
	}
	return nil
}

func (w *writer) insertGroup(ctx context.Context, g domain.TransferGroup, res *ImportResult) (domain.TransferGroupID, error) {
	g, err := w.r.Transfers().Insert(ctx, g)
	if err != nil {
		return 0, fmt.Errorf("create transfer: %w", err)
	}
	res.Transfers++
	return g.ID, nil
}

// free reports whether row i is included and not linked to a transfer yet.
func (w *writer) free(i int) bool {
	return i >= 0 && i < len(w.p.Rows) && w.p.Rows[i].Include && w.txs[i].TransferGroupID == 0
}

// partnerOf returns the partner of a proposal, a prepared row or an archived movement, or nil
// when it cannot be linked any more (excluded, or linked meanwhile).
func (w *writer) partnerOf(ctx context.Context, pr TransferProposal) (*domain.Transaction, error) {
	if pr.Other >= 0 {
		if !w.free(pr.Other) {
			return nil, nil
		}
		return &w.txs[pr.Other], nil
	}
	archived, err := w.r.Transactions().Get(ctx, pr.Existing)
	if err != nil {
		return nil, fmt.Errorf("get transaction %d: %w", pr.Existing, err)
	}
	if archived.TransferGroupID != 0 {
		return nil, nil
	}
	return &archived, nil
}

// accept links the row of an accepted proposal to its partner and saves an archived partner.
func (w *writer) accept(ctx context.Context, pr TransferProposal, res *ImportResult) error {
	if !w.free(pr.Row) {
		return nil // excluded, or already linked by its label
	}
	partner, err := w.partnerOf(ctx, pr)
	if err != nil || partner == nil {
		return err
	}
	mine := &w.txs[pr.Row]
	out, in := mine, partner
	if mine.Amount.Sign() > 0 {
		out, in = partner, mine
	}
	g, err := newGroup(*out, *in)
	if err != nil {
		return err
	}
	id, err := w.insertGroup(ctx, g, res)
	if err != nil {
		return err
	}
	for _, t := range []*domain.Transaction{mine, partner} {
		t.TransferGroupID, t.Kind = id, domain.KindTransfer
	}
	if pr.Other < 0 {
		if err := w.r.Transactions().Update(ctx, *partner); err != nil {
			return fmt.Errorf("link transaction %d: %w", partner.ID, err)
		}
	}
	return nil
}
