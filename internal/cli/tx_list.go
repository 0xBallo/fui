package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/cli/render"
	"github.com/0xballo/fui/internal/domain"
)

// newTxListCmd lists transactions, newest first by default, with every filterflags.go flag plus
// --after-date/--after-id paging.
func newTxListCmd(deps *Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List transactions",
		Example: "  fui tx list --account Checking --from 2026-01-01 --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTxList(cmd, deps)
		},
	}
	registerFilterFlags(cmd)
	cmd.Flags().String("after-date", "", "resume after this ISO date (from the previous page; requires --after-id)")
	cmd.Flags().Int64("after-id", 0, "resume after this transaction id (from the previous page; requires --after-date)")
	return cmd
}

func runTxList(cmd *cobra.Command, deps *Deps) error {
	rt, err := runtimeOf(cmd, deps)
	if err != nil {
		return err
	}
	req, err := txListRequest(cmd)
	if err != nil {
		return err
	}
	page, err := deps.Service.ListTx(cmd.Context(), req)
	if err != nil {
		return err
	}
	if err := render.WriteTxPage(deps.Stdout, rt.format, deps.Locale(), rt.color, page); err != nil {
		return err
	}
	if page.Next != nil && rt.format == render.Table {
		if _, err := fmt.Fprintf(deps.Stdout, "More rows: --after-date %s --after-id %d\n", page.Next.Date, page.Next.ID); err != nil {
			return fmt.Errorf("write pagination hint: %w", err)
		}
	}
	return nil
}

// txListRequest reads the shared filter flags and tx list's own paging flags into a
// ListTxRequest.
func txListRequest(cmd *cobra.Command) (app.ListTxRequest, error) {
	req, err := readFilterFlags(cmd)
	if err != nil {
		return app.ListTxRequest{}, err
	}
	afterDate, _ := cmd.Flags().GetString("after-date")
	afterID, _ := cmd.Flags().GetInt64("after-id")
	idSet := cmd.Flags().Changed("after-id")
	switch {
	case afterDate == "" && !idSet:
		return req, nil
	case afterDate == "" || !idSet:
		return app.ListTxRequest{}, invalidFilterError("--after-date and --after-id form one cursor and must be given together")
	case afterID < 1:
		return app.ListTxRequest{}, invalidFilterError("--after-id must be a transaction id (got %d)", afterID)
	case req.Sort != "" && req.Sort != domain.TxSortDate:
		return app.ListTxRequest{}, invalidFilterError("--after-date/--after-id resume a date-sorted list and cannot be combined with --sort %s", req.Sort)
	}
	d, err := domain.ParseDate(afterDate)
	if err != nil {
		return app.ListTxRequest{}, err
	}
	req.After = &app.TxCursor{Date: d, ID: domain.TransactionID(afterID)}
	return req, nil
}
