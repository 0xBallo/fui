package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xballo/fui/internal/app/lending"
	"github.com/0xballo/fui/internal/cli/render"
	"github.com/0xballo/fui/internal/domain"
)

// newLoanLinkCmd links existing payments (usually imported) to a loan: each one pays an
// installment and is split into principal, interest and fees, or, with --prepayment, one payment
// is a partial prepayment that produces a new schedule version.
func newLoanLinkCmd(deps *Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link TX_ID...",
		Short: "Link payments to a loan as installments or a partial prepayment",
		Args:  minArgs(1),
		Example: "  fui loan link 412 418 425 --loan Mutuo\n" +
			"  fui loan link 412 --loan Mutuo --due 2025-04-01\n" +
			"  fui loan link 530 --loan Mutuo --prepayment --mode reduce_term",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLoanLink(cmd, deps, args)
		},
	}
	cmd.Flags().String("loan", "", "the loan the payments belong to (required)")
	cmd.Flags().String("due", "", "due date of the installment the single payment pays (default: the closest unpaid one within 15 days)")
	cmd.Flags().Bool("prepayment", false, "the single payment is a partial prepayment on its date")
	cmd.Flags().String("mode", "", "reduce_installment or reduce_term (required with --prepayment)")
	return cmd
}

func runLoanLink(cmd *cobra.Command, deps *Deps, args []string) error {
	if err := requireLoans(deps); err != nil {
		return err
	}
	rt, err := runtimeOf(cmd, deps)
	if err != nil {
		return err
	}
	enabled, err := enabledModulesFromDeps(deps)
	if err != nil {
		return err
	}
	req := lending.LinkRequest{}
	req.Loan, _ = cmd.Flags().GetString("loan")
	req.Due, _ = cmd.Flags().GetString("due")
	req.Prepayment, _ = cmd.Flags().GetBool("prepayment")
	req.Mode, _ = cmd.Flags().GetString("mode")
	if strings.TrimSpace(req.Loan) == "" {
		return missingFieldError("loan")
	}
	for _, arg := range args {
		for _, part := range strings.Split(arg, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 {
				return &domain.Error{
					Code: domain.CodeInvalidValue, Message: fmt.Sprintf("invalid transaction id %q", part),
					Details: map[string]any{"field": "id"},
				}
			}
			req.TxIDs = append(req.TxIDs, domain.TransactionID(id))
		}
	}
	ctx := cmd.Context()
	plan, err := deps.Loans.PlanLink(ctx, enabled, req)
	if err != nil {
		return err
	}
	return writeChange(cmd, deps, rt, plan.Plan, func() error {
		if err := deps.Loans.ApplyLink(ctx, plan); err != nil {
			return err
		}
		return render.WriteLoanLink(deps.Stdout, rt.format, deps.Locale(), plan)
	})
}
