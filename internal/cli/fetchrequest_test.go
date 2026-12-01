package cli

import (
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

// TestFetchRequestMakesFileAbsolute guards external connectors, which run in another working directory.
func TestFetchRequestMakesFileAbsolute(t *testing.T) {
	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().String("profile", "", "")
	cmd.Flags().String("account", "", "")
	cmd.Flags().String("since", "", "")
	got := fetchRequest(cmd, filepath.Join("data", "statement.csv"))
	if got.File == nil || !filepath.IsAbs(*got.File) || filepath.Base(*got.File) != "statement.csv" {
		t.Fatalf("File = %v, want an absolute path", got.File)
	}
}
