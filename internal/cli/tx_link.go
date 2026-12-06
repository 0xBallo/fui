package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/domain"
)

// newTxLinkCmd links two existing transactions as the legs of a transfer.
func newTxLinkCmd(deps *Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "link ID ID",
		Short: "Link two transactions as a transfer",
		Long: "Turn two existing transactions on different accounts into the two legs of one transfer. " +
			"The outflow is the source leg; the order of the IDs does not matter.",
		Args:    exactArgs(2),
		Example: "  fui tx link 74 1523",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTxLink(cmd, deps, args[0], args[1])
		},
	}
}

func runTxLink(cmd *cobra.Command, deps *Deps, aArg, bArg string) error {
	rt, err := runtimeOf(cmd, deps)
	if err != nil {
		return err
	}
	a, err := strconv.ParseInt(aArg, 10, 64)
	if err != nil {
		return missingFieldError("id")
	}
	b, err := strconv.ParseInt(bArg, 10, 64)
	if err != nil {
		return missingFieldError("id")
	}
	ctx := cmd.Context()
	plan, err := deps.Service.PlanLinkTransfer(ctx, app.LinkTransferRequest{
		A: domain.TransactionID(a), B: domain.TransactionID(b),
	})
	if err != nil {
		return err
	}
	return writeChange(cmd, deps, rt, plan.Plan, func() error {
		res, err := deps.Service.ApplyLinkTransfer(ctx, plan)
		if err != nil {
			return err
		}
		return renderTransfer(ctx, deps, rt, app.TransferResult{Group: res.Group, Out: res.Out, In: res.In})
	})
}
