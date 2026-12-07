package cmd

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/output"
	"golang.org/x/term"
)

// Version is set at build time with -ldflags "-X .../cmd.Version=...".
var Version = "2.0.0"

var (
	formatFlag string
	prettyFlag bool
)

var rootCmd = &cobra.Command{
	Use:   "amail",
	Short: "CLI for Apple Mail.app automation via Apple Events",
	Long: `amail drives Apple Mail.app through Apple Events (JXA). No credentials,
no IMAP, no network access of its own.

Message ids are Mail's numeric ids: global across accounts, so commands that
change messages need only ids. A moved message gets a new id.

Output is a table on a terminal and a JSON envelope when piped or with
--format json: {"ok", "data", "error", "meta"}.`,
	SilenceUsage: true,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func init() {
	rootCmd.Version = Version
	output.Version = Version
	rootCmd.PersistentFlags().StringVar(&formatFlag, "format", "", "output format: json")
	rootCmd.PersistentFlags().BoolVar(&prettyFlag, "pretty", false, "pretty-print JSON output")
	rootCmd.PersistentFlags().BoolVar(&noCacheFlag, "no-cache", false, "don't read or write amail's cache")
	rootCmd.PersistentFlags().BoolVar(&forceRefreshFlag, "force-refresh", false, "ignore cached data and refresh the cache")
}

// isJSON returns true when output should be JSON (--format json or stdout is not a TTY).
func isJSON(cmd *cobra.Command) bool {
	if formatFlag == "json" {
		return true
	}
	return !term.IsTerminal(int(os.Stdout.Fd()))
}
