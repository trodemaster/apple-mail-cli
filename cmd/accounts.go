package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var accountsCmd = &cobra.Command{
	Use:   "accounts",
	Short: "List configured mail accounts (cached 24 h)",
	RunE: func(cmd *cobra.Command, args []string) error {
		accounts, cachedAt, err := cachedFetch("accounts", accountsCacheTTL, mail.ListAccounts)
		if err != nil {
			return fail(cmd, "accounts", "executionFailed", err)
		}
		if isJSON(cmd) {
			if cachedAt.IsZero() {
				output.PrintJSON("accounts", accounts, prettyFlag)
			} else {
				output.PrintCachedJSON("accounts", accounts, cachedAt, prettyFlag)
			}
			return nil
		}
		t := output.NewTable("NAME", "EMAILS", "TYPE", "ENABLED")
		for _, a := range accounts {
			t.AddRow(a.Name, strings.Join(a.EmailAddresses, ", "), a.Type, yesNo(a.Enabled))
		}
		fmt.Printf("%d account(s)\n\n", len(accounts))
		t.Print()
		return nil
	},
}

func init() {
	rootCmd.AddCommand(accountsCmd)
}
