package cmd

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var mailboxesCmd = &cobra.Command{
	Use:   "mailboxes",
	Short: "List mailboxes (and mark whole mailboxes read)",
	Long: `List mailboxes with unread counts, read live from Mail (about 0.1 s).
--counts adds total message counts (one call per mailbox, a few seconds).`,
	RunE: runMailboxesList,
}

var mailboxesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List mailboxes (same as plain `amail mailboxes`)",
	RunE:  runMailboxesList,
}

func runMailboxesList(cmd *cobra.Command, args []string) error {
	account, _ := cmd.Flags().GetString("account")
	counts, _ := cmd.Flags().GetBool("counts")
	mailboxes, err := mail.ListMailboxes(account, counts)
	if err != nil {
		return fail(cmd, "mailboxes", "executionFailed", err)
	}
	if isJSON(cmd) {
		output.PrintJSON("mailboxes", mailboxes, prettyFlag)
		return nil
	}
	headers := []string{"NAME", "ACCOUNT", "UNREAD"}
	if counts {
		headers = append(headers, "TOTAL")
	}
	t := output.NewTable(headers...)
	for _, m := range mailboxes {
		row := []string{m.Name, m.Account, strconv.Itoa(m.UnreadCount)}
		if m.TotalCount != nil {
			row = append(row, strconv.Itoa(*m.TotalCount))
		}
		t.AddRow(row...)
	}
	fmt.Printf("%d mailbox(es)\n\n", len(mailboxes))
	t.Print()
	return nil
}

var mailboxesMarkReadCmd = &cobra.Command{
	Use:   "mark-read (--mailbox NAME | --trash | --junk | --archive | --all)",
	Short: "Mark every message in a mailbox read (or --unread)",
	Long: `Mark every message in a mailbox read, or unread with --unread.

--trash and --junk use each account's trash/junk mailbox as Mail knows it;
--archive uses each account's mailbox named Archive; --all is all three.
--account limits these to one account. Try --dry-run first: it only counts.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		account, _ := f.GetString("account")
		mailbox, _ := f.GetString("mailbox")
		unread, _ := f.GetBool("unread")
		dryRun, _ := f.GetBool("dry-run")
		var kinds []string
		all, _ := f.GetBool("all")
		for _, k := range []string{"trash", "junk", "archive"} {
			if v, _ := f.GetBool(k); v || all {
				kinds = append(kinds, k)
			}
		}
		if mailbox == "" && len(kinds) == 0 {
			return fail(cmd, "mailboxes mark-read", "invalidArgs", errors.New("give --mailbox NAME or one of --trash, --junk, --archive, --all"))
		}
		res, err := mail.MarkMailboxesRead(account, mailbox, kinds, unread, dryRun)
		if err != nil {
			return fail(cmd, "mailboxes mark-read", "executionFailed", err)
		}
		if !dryRun {
			invalidateMessageCaches()
		}
		if isJSON(cmd) {
			output.PrintJSON("mailboxes mark-read", res, prettyFlag)
			return nil
		}
		verb := "marked read"
		if unread {
			verb = "marked unread"
		}
		if dryRun {
			verb = "would be " + verb
		}
		t := output.NewTable("ACCOUNT", "MAILBOX", "MESSAGES", "ERROR")
		for _, m := range res.Mailboxes {
			t.AddRow(m.Account, m.Mailbox, strconv.Itoa(m.Changed), m.Error)
		}
		t.Print()
		total := 0
		for _, m := range res.Mailboxes {
			total += m.Changed
		}
		fmt.Printf("\n%d message(s) %s\n", total, verb)
		return nil
	},
}

func init() {
	for _, c := range []*cobra.Command{mailboxesCmd, mailboxesListCmd} {
		c.Flags().String("account", "", "only this account")
		c.Flags().Bool("counts", false, "include total message counts (slower)")
	}
	f := mailboxesMarkReadCmd.Flags()
	f.String("account", "", "only this account")
	f.String("mailbox", "", "mailbox to mark")
	f.Bool("trash", false, "each account's trash")
	f.Bool("junk", false, "each account's junk")
	f.Bool("archive", false, "each account's Archive mailbox")
	f.Bool("all", false, "--trash --junk --archive")
	f.Bool("unread", false, "mark unread instead")
	f.Bool("dry-run", false, "only count what would change")
	mailboxesCmd.AddCommand(mailboxesListCmd, mailboxesMarkReadCmd)
	rootCmd.AddCommand(mailboxesCmd)
}
