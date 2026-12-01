package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// scanInterspersed splits args into the flag tokens and the positional arguments of a command
// whose cobra flag parsing is disabled (fui add, fui transfer), so a signed amount ("-12,50") or
// a description starting with "-" is not mistaken for a flag by pflag. A token is a flag only
// when it names a flag known to cmd: "--name", "--name=value", "-x" or "-x=value"; its value is
// the next token. Anything else -- "-12,50", "- refund", "-rimborso" -- is positional. A bare
// "--" is skipped (it is only an optional marker before the amount: flags after it still apply,
// as in the help examples); an unknown "--name" before it is a usage error. help is true when
// -h/--help was given.
func scanInterspersed(cmd *cobra.Command, args []string) (flagArgs, positional []string, help bool, err error) {
	flags := cmd.Flags()
	afterSep := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" && !afterSep {
			afterSep = true
			continue
		}
		f, hasValue, isFlag := lookupFlagToken(flags, a)
		if !isFlag {
			if strings.HasPrefix(a, "--") && len(a) > 2 && !afterSep {
				return nil, nil, false, newUsageError(fmt.Errorf("unknown flag: %s", a))
			}
			positional = append(positional, a)
			continue
		}
		if f == nil { // -h / --help
			return nil, nil, true, nil
		}
		flagArgs = append(flagArgs, a)
		if hasValue || f.NoOptDefVal != "" {
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, false, newUsageError(fmt.Errorf("flag needs an argument: %s", a))
		}
		i++
		flagArgs = append(flagArgs, args[i])
	}
	return flagArgs, positional, false, nil
}

// lookupFlagToken resolves tok to a known flag. f is nil for -h/--help. hasValue is true when the
// token carries its own "=value".
func lookupFlagToken(flags *pflag.FlagSet, tok string) (f *pflag.Flag, hasValue, isFlag bool) {
	switch {
	case tok == "-h" || tok == "--help":
		return nil, false, true
	case strings.HasPrefix(tok, "--") && len(tok) > 2:
		name, _, hasValue := strings.Cut(tok[2:], "=")
		if f := flags.Lookup(name); f != nil {
			return f, hasValue, true
		}
	case strings.HasPrefix(tok, "-") && len(tok) >= 2:
		short := tok[1:2]
		rest := tok[2:]
		if rest != "" && !strings.HasPrefix(rest, "=") {
			return nil, false, false
		}
		if f := flags.ShorthandLookup(short); f != nil {
			return f, rest != "", true
		}
	}
	return nil, false, false
}

// splitLeadingPositional parses the arguments of a command with disabled flag parsing (fui add)
// whose first positional argument is a required, possibly negative, amount. Flags may appear
// anywhere, before or after the amount and with or without a "--" marker; see scanInterspersed.
// It returns the amount, the remaining positionals, and help when -h/--help was requested.
func splitLeadingPositional(cmd *cobra.Command, args []string) (first string, rest []string, help bool, err error) {
	flagArgs, pos, help, err := scanInterspersed(cmd, args)
	if help || err != nil {
		return "", nil, help, err
	}
	if err := cmd.Flags().Parse(flagArgs); err != nil {
		return "", nil, false, newUsageError(fmt.Errorf("parse flags: %w", err))
	}
	if len(pos) == 0 {
		return "", nil, false, missingFieldError("amount")
	}
	return pos[0], pos[1:], false, nil
}

// splitOptionalLeadingPositional works like splitLeadingPositional, but the amount is optional:
// fui transfer accepts it either as "fui transfer 500 --from ... --to ..." or as "--amount 500".
// The first positional is only taken as the amount when it looks like one (an optional sign
// followed by a digit), otherwise it stays in rest. hasAmount tells whether one was given.
func splitOptionalLeadingPositional(cmd *cobra.Command, args []string) (amount string, hasAmount bool, rest []string, help bool, err error) {
	flagArgs, pos, help, err := scanInterspersed(cmd, args)
	if help || err != nil {
		return "", false, nil, help, err
	}
	if err := cmd.Flags().Parse(flagArgs); err != nil {
		return "", false, nil, false, newUsageError(fmt.Errorf("parse flags: %w", err))
	}
	if len(pos) > 0 && looksLikeAmount(pos[0]) {
		return pos[0], true, pos[1:], false, nil
	}
	return "", false, pos, false, nil
}

// looksLikeAmount reports whether s could be a positional amount rather than a flag: an optional
// "+"/"-" followed by a digit.
func looksLikeAmount(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		i++
	}
	return i < len(s) && s[i] >= '0' && s[i] <= '9'
}
