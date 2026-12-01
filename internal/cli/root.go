package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/0xballo/fui/internal/cli/render"
	"github.com/0xballo/fui/internal/module"
)

type topLevelModuleCommand struct {
	command *cobra.Command
	module  module.ID
}

// NewRoot builds the fui command tree. With no subcommand it starts the TUI via deps.RunTUI.
func NewRoot(deps *Deps) *cobra.Command {
	root := &cobra.Command{
		Use:           "fui",
		Short:         "Local-first personal finance CLI and TUI",
		Long:          "fui is a local-first personal finance tool: a CLI for scripts and agents, a TUI for everyday use, one SQLite archive.",
		Example:       "  fui init --currency EUR\n  fui add -12,50 Esselunga -c Groceries -a Checking\n  fui account list --json",
		Version:       deps.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return newUsageError(fmt.Errorf("unknown command %q for %q", args[0], "fui"))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if deps.RunTUI == nil {
				return fmt.Errorf("fui: no TUI available in this build")
			}
			return deps.RunTUI(cmd.Context())
		},
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return newUsageError(err) })
	registerPersistentFlags(root)
	root.PersistentPreRunE = moduleGate(deps)
	addTopLevelModuleCommands(root, topLevelCommands(deps))
	help := newHelpJSONCmd(deps)
	annotateModule(help, module.Core)
	root.SetHelpCommand(help) // cobra would otherwise add its own "help" next to ours
	rejectUnknownSubcommands(root)
	if err := configureDynamicCompletions(root, deps); err != nil {
		root.PersistentPreRunE = func(*cobra.Command, []string) error { return err }
	}
	if err := configureModuleCommands(root, deps); err != nil {
		root.PersistentPreRunE = func(*cobra.Command, []string) error { return err }
	}
	return root
}

// newTxCmdWithTags is the tx group plus the tag and split subcommands, which V32 registers here
// because tx.go belongs to the MVP command set.
func newTxCmdWithTags(deps *Deps) *cobra.Command {
	cmd := newTxCmd(deps)
	cmd.AddCommand(newTxTagCmd(deps), newTxUntagCmd(deps), newTxSplitCmd(deps), newTxUnsplitCmd(deps))
	return cmd
}

// newReportCmdWithCompare is the report group plus `report compare` (W19), which report.go does
// not register itself.
func newReportCmdWithCompare(deps *Deps) *cobra.Command {
	cmd := newReportCmd(deps)
	cmd.AddCommand(NewReportCompareCmd(deps))
	return cmd
}

// topLevelCommands lists every top-level command with the module that owns it.
func topLevelCommands(deps *Deps) []topLevelModuleCommand {
	return []topLevelModuleCommand{
		{command: newInitCmd(deps), module: module.Core},
		{command: newModuleCmd(deps), module: module.Core},
		{command: newAddCmd(deps), module: module.Core},
		{command: newTxCmdWithTags(deps), module: module.Core},
		{command: newTransferCmd(deps), module: module.Core},
		{command: newAccountCmd(deps), module: module.Core},
		{command: newCategoryCmd(deps), module: module.Core},
		{command: newFXCmd(deps), module: module.Core},
		{command: newBackupCmd(deps), module: module.Core},
		{command: newRestoreCmd(deps), module: module.Core},
		{command: newResetCmd(deps), module: module.Core},
		{command: newConfigCmd(deps), module: module.Core},
		{command: newForecastCmd(deps), module: module.Recurring},
		{command: newReportCmdWithCompare(deps), module: module.Core},
		{command: newKPICmd(deps), module: module.Core},
		{command: newCompletionCmd(), module: module.Core},
		{command: newImportCmd(deps), module: module.Core},
		{command: newExportCmd(deps), module: module.Core},
		{command: newConnectorCmd(deps), module: module.Core},
		{command: newSkillCmd(deps), module: module.Core},
		{command: newTagCmd(deps), module: module.Core},
		{command: newPayeeCmd(deps), module: module.Core},
		{command: newRuleCmd(deps), module: module.Core},
		{command: newReconcileCmd(deps), module: module.Core},
		{command: newBudgetCmd(deps), module: module.Budget},
		{command: newRecurringCmd(deps), module: module.Recurring},
		{command: newLoanCmd(deps), module: module.Loans},
		{command: NewSecurityCmd(deps, deps.Investing), module: module.Investments},
		{command: NewInvestCmd(deps, deps.Investing), module: module.Investments},
		{command: NewPositionCmd(deps, deps.Investing), module: module.Investments},
		{command: NewAssetCmd(deps, deps.Assets), module: module.Assets},
		{command: NewSimulateCmd(deps, deps.Simulating), module: SimulateModule},
		{command: NewInsightsCmd(deps), module: InsightsModule},
		{command: newUndoCmd(deps), module: module.Core},
	}
}

func addTopLevelModuleCommands(root *cobra.Command, entries []topLevelModuleCommand) {
	for _, entry := range entries {
		annotateModule(entry.command, entry.module)
		root.AddCommand(entry.command)
	}
}

// rejectUnknownSubcommands makes every bare command group (subcommands but no action of its own)
// fail with a usage error on an unknown subcommand, instead of cobra's default of printing the
// group's help and exiting 0. With no argument the group still prints its help.
func rejectUnknownSubcommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		rejectUnknownSubcommands(c)
	}
	if cmd.Parent() == nil || cmd.Runnable() || !cmd.HasSubCommands() {
		return
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) > 0 {
			return newUsageError(fmt.Errorf("unknown command %q for %q", args[0], c.CommandPath()))
		}
		return c.Help()
	}
}

// exactArgs wraps cobra.ExactArgs(n) so a wrong argument count is a usageError, classified as
// ExitUserError, instead of the ExitDataError every other non-domain error defaults to.
func exactArgs(n int) cobra.PositionalArgs {
	validate := cobra.ExactArgs(n)
	return func(cmd *cobra.Command, args []string) error {
		return newUsageError(validate(cmd, args))
	}
}

// noArgs wraps cobra.NoArgs the same way exactArgs wraps cobra.ExactArgs.
func noArgs() cobra.PositionalArgs {
	validate := cobra.NoArgs
	return func(cmd *cobra.Command, args []string) error {
		return newUsageError(validate(cmd, args))
	}
}

// registerPersistentFlags defines the flags common to every command, per the technical spec.
func registerPersistentFlags(root *cobra.Command) {
	root.PersistentFlags().Bool("json", false, "output as JSON (snake_case, amounts in minor units)")
	root.PersistentFlags().Bool("csv", false, "output as RFC 4180 CSV")
	root.PersistentFlags().Bool("no-input", false, "never prompt; fail with missing_field instead")
	root.PersistentFlags().Bool("dry-run", false, "show the plan of a write without applying it")
	root.PersistentFlags().Bool("yes", false, "confirm a bulk write or an agent-mode write")
	root.PersistentFlags().String("db", "", "path to the archive (default: XDG data dir)")
	root.PersistentFlags().BoolP("verbose", "v", false, "verbose logging, including connector stderr")
}

// Execute runs the command tree built from deps over args and returns the process exit code. On
// failure it writes the error to deps.Stderr in the format the failing invocation requested.
func Execute(ctx context.Context, deps *Deps, args []string) int {
	root := NewRoot(deps)
	root.SetArgs(args)
	root.SetIn(deps.Stdin)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	ran, err := root.ExecuteContextC(ctx)
	if err == nil {
		return ExitOK
	}
	rt, rtErr := runtimeOf(ran, deps)
	asJSON := rtErr == nil && rt.format == render.JSON
	if rtErr != nil {
		// Conflicting flags: the format cannot be resolved, so fall back to agent mode or an explicit --json.
		jsonFlag, _ := ran.Flags().GetBool("json")
		asJSON = jsonFlag || (deps.Config != nil && deps.Config.AgentMode)
	}
	if werr := render.WriteError(deps.Stderr, asJSON, err); werr != nil {
		fmt.Fprintln(deps.Stderr, err) //nolint:errcheck // last-resort fallback, stderr itself is failing
	}
	return ExitCode(err)
}
