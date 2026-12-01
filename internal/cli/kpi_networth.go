package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/0xballo/fui/internal/app"
	"github.com/0xballo/fui/internal/app/assetting"
	"github.com/0xballo/fui/internal/app/reporting"
	"github.com/0xballo/fui/internal/domain"
	"github.com/0xballo/fui/internal/module"
)

// newKPINetWorthCmd computes UC-04's net worth: every account balance converted to the base
// currency, plus the total, as of --at (default today).
func newKPINetWorthCmd(deps *Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "networth",
		Short:   "Compute the net worth KPI (every account balance converted to the base currency)",
		Example: "  fui kpi networth --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runKPINetWorth(cmd, deps)
		},
	}
	cmd.Flags().String("at", "", "evaluate as of this date (default: today)")
	cmd.Flags().Bool("include-archived", false, "include archived accounts")
	return cmd
}

func runKPINetWorth(cmd *cobra.Command, deps *Deps) error {
	rt, err := runtimeOf(cmd, deps)
	if err != nil {
		return err
	}
	at, _ := cmd.Flags().GetString("at")
	includeArchived, _ := cmd.Flags().GetBool("include-archived")
	nw, err := deps.Service.NetWorth(cmd.Context(), app.NetWorthRequest{At: at, IncludeArchived: includeArchived})
	if err != nil {
		return err
	}
	point, err := netWorthPoint(cmd, deps, at, includeArchived)
	if err != nil {
		return err
	}
	items, err := netWorthAssetItems(cmd, deps, at)
	if err != nil {
		return err
	}
	return writeKPINetWorth(deps.Stdout, rt.format, deps.Locale(), rt.color, nw, point, items)
}

// netWorthAssetItems itemizes the assets for display only; totals never depend on it. It
// returns nil when the assets module is off or the service is not wired.
func netWorthAssetItems(cmd *cobra.Command, deps *Deps, at string) ([]assetting.Item, error) {
	if deps.Assets == nil {
		return nil, nil
	}
	enabled, err := enabledModulesFromDeps(deps)
	if err != nil {
		return nil, err
	}
	if !enabled.Has(module.Assets) {
		return nil, nil
	}
	items, err := deps.Assets.List(cmd.Context(), enabled, at)
	if err != nil {
		return nil, fmt.Errorf("list assets: %w", err)
	}
	return items, nil
}

func netWorthPoint(cmd *cobra.Command, deps *Deps, at string, includeArchived bool) (reporting.NetWorthPoint, error) {
	analytics, err := requireAnalytics(deps)
	if err != nil {
		return reporting.NetWorthPoint{}, err
	}
	var date domain.Date // zero means today
	if at != "" {
		var err error
		if date, err = domain.ParseDate(at); err != nil {
			return reporting.NetWorthPoint{}, err
		}
	}
	return analytics.NetWorthAtWith(cmd.Context(), date, reporting.NetWorthOptions{ExcludeArchived: !includeArchived})
}
