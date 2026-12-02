package config

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/0xballo/fui/internal/module"
)

// Validate checks whether all configuration values satisfy required constraints.
// Any invalid value results in an error explicitly naming the offending key.
func (c *Config) Validate() error {
	if err := validateCurrency(c.Currency); err != nil {
		return err
	}
	if err := validateLocale(c.Locale); err != nil {
		return err
	}
	if err := validateMonthStartDay(c.MonthStartDay); err != nil {
		return err
	}
	if err := validateWeekStart(c.WeekStart); err != nil {
		return err
	}
	if err := validateTheme(c.Theme); err != nil {
		return err
	}
	if err := validateThemeFlavor("theme_light", c.ThemeLight); err != nil {
		return err
	}
	if err := validateThemeFlavor("theme_dark", c.ThemeDark); err != nil {
		return err
	}
	if err := validateModulesEnabled(c.Modules.Enabled); err != nil {
		return err
	}
	if err := validateBudgetMode(c.Budget.Mode); err != nil {
		return err
	}
	if err := validateBackupKeep(c.Backup.Keep); err != nil {
		return err
	}
	if err := validateTimeout(c.Connectors.Timeout); err != nil {
		return err
	}
	if err := validateForecastHorizon(string(c.Forecast.Horizon)); err != nil {
		return err
	}
	if err := validateInsights(c); err != nil {
		return err
	}
	return validateProfiles(c.Import.Profiles)
}

// ValidateCurrency checks a base currency value (3 upper-case letters), as config validation does.
func ValidateCurrency(curr string) error { return validateCurrency(curr) }

func validateCurrency(curr string) error {
	if len(curr) != 3 {
		return inputErrorf("invalid value for key %q: %q (expected 3-letter ISO code)", "currency", curr)
	}
	for _, r := range curr {
		if !unicode.IsLetter(r) || !unicode.IsUpper(r) {
			return inputErrorf("invalid value for key %q: %q (expected 3-letter ISO code)", "currency", curr)
		}
	}
	return nil
}

func validateLocale(loc string) error {
	switch loc {
	case LocaleIT, LocaleUS:
		return nil
	default:
		return inputErrorf("invalid value for key %q: %q (allowed: %s, %s)", "locale", loc, LocaleIT, LocaleUS)
	}
}

func validateMonthStartDay(day int) error {
	if day < 1 || day > 31 {
		return inputErrorf("invalid value for key %q: %d (must be between 1 and 31)", "month_start_day", day)
	}
	return nil
}

func validateWeekStart(ws string) error {
	switch strings.ToLower(ws) {
	case WeekStartMonday, WeekStartSunday:
		return nil
	default:
		return inputErrorf("invalid value for key %q: %q (allowed: %s, %s)", "week_start", ws, WeekStartMonday, WeekStartSunday)
	}
}

func validateTheme(th string) error {
	switch th {
	case ThemeAuto, ThemeLatte, ThemeFrappe, ThemeMacchiato, ThemeMocha, ThemeTerminal, ThemeHighContrast:
		return nil
	default:
		return inputErrorf("invalid value for key %q: %q (allowed: %s)", "theme", th, strings.Join(allThemes(), ", "))
	}
}

func validateThemeFlavor(key, value string) error {
	for _, f := range themeFlavors {
		if value == f {
			return nil
		}
	}
	return inputErrorf("invalid value for key %q: %q (allowed: %s)", key, value, strings.Join(themeFlavors, ", "))
}

func allThemes() []string {
	return []string{ThemeAuto, ThemeLatte, ThemeFrappe, ThemeMacchiato, ThemeMocha, ThemeTerminal, ThemeHighContrast}
}

func validateBudgetMode(mode string) error {
	switch mode {
	case BudgetModeCap, BudgetModeEnvelope:
		return nil
	default:
		return inputErrorf("invalid value for key %q: %q (allowed: %s, %s)", "budget.mode", mode, BudgetModeCap, BudgetModeEnvelope)
	}
}

func validateBackupKeep(keep int) error {
	if keep <= 0 {
		return inputErrorf("invalid value for key %q: %d (must be greater than 0)", "backup.keep", keep)
	}
	return nil
}

func validateTimeout(d Duration) error {
	if d.Duration() <= 0 {
		return inputErrorf("invalid value for key %q: must be positive duration", "connectors.timeout")
	}
	return nil
}

func validateForecastHorizon(value string) error {
	_, err := normalizeHorizon("forecast.horizon", value)
	return err
}

// normalizeHorizon checks value is "Nd", "Nw", "Nm" or a bare number of days (N > 0) and returns
// it with the unit made explicit.
func normalizeHorizon(key, value string) (string, error) {
	in := strings.TrimSpace(value)
	digits, unit := in, "d"
	if in != "" && strings.ContainsRune("dwm", rune(in[len(in)-1])) {
		digits, unit = in[:len(in)-1], in[len(in)-1:]
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n <= 0 || digits[0] == '+' {
		return "", inputErrorf("invalid value for key %q: %q (expected Nd, Nw, Nm or a number of days greater than 0)", key, value)
	}
	return strconv.Itoa(n) + unit, nil
}

func validateModulesEnabled(ids []module.ID) error {
	if _, err := module.Validate(ids); err != nil {
		return inputErrorf("invalid value for key %q: %w", "modules.enabled", err)
	}
	return nil
}

func validateProfiles(profiles map[string]CSVProfile) error {
	for name, p := range profiles {
		if p.DateColumn == "" {
			return inputErrorf("invalid value for key %q: must not be empty", fmt.Sprintf("import.profiles.%s.date_column", name))
		}
		if p.DescriptionColumn == "" {
			return inputErrorf("invalid value for key %q: must not be empty", fmt.Sprintf("import.profiles.%s.description_column", name))
		}
		hasAmount := p.AmountColumn != ""
		hasDebitCredit := p.DebitColumn != "" && p.CreditColumn != ""
		if !hasAmount && !hasDebitCredit {
			return inputErrorf("invalid value for key %q: either amount_column or both debit_column and credit_column must be specified", fmt.Sprintf("import.profiles.%s.amount_column", name))
		}
		if p.DateFormat == "" {
			return inputErrorf("invalid value for key %q: must not be empty", fmt.Sprintf("import.profiles.%s.date_format", name))
		}
		if p.SkipRows < 0 {
			return inputErrorf("invalid value for key %q: must be non-negative", fmt.Sprintf("import.profiles.%s.skip_rows", name))
		}
	}
	return nil
}
