package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var messagesCmd = &cobra.Command{
	Use:   "messages",
	Short: "List, show, search and change messages",
	Long: `List, show, search and change messages.

IDs are Mail's numeric message ids (the "id" field). They are global across
accounts, so show, open, mark, flag, move, archive and delete need only ids.
Moving, archiving or deleting a message gives it a new id. The RFC
Message-ID header is the "messageId" field.`,
}

// parseWhen accepts YYYY-MM-DD, "YYYY-MM-DD HH:MM", RFC 3339, or a relative
// age such as 36h, 7d or 2w (before now). Dates are local time.
func parseWhen(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if n := len(s); n > 1 {
		if v, err := strconv.Atoi(s[:n-1]); err == nil && v >= 0 {
			switch s[n-1] {
			case 'h':
				return time.Now().Add(-time.Duration(v) * time.Hour), nil
			case 'd':
				return time.Now().AddDate(0, 0, -v), nil
			case 'w':
				return time.Now().AddDate(0, 0, -7*v), nil
			}
		}
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02 15:04", "2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("can't parse date %q (use YYYY-MM-DD, RFC 3339, or 36h/7d/2w)", s)
}

func shortDate(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.Local().Format("2006-01-02 15:04")
}

func printMessageTable(msgs []mail.Message, withMailbox bool) {
	headers := []string{"ID", "DATE", "SENDER", "SUBJECT", "R", "F"}
	if withMailbox {
		headers = append(headers, "MAILBOX")
	}
	t := output.NewTable(headers...)
	for _, m := range msgs {
		r, f := "", ""
		if m.Read {
			r = "r"
		}
		if m.Flagged {
			f = "f"
		}
		row := []string{strconv.FormatInt(m.ID, 10), shortDate(m.DateReceived), truncate(m.Sender, 40), truncate(m.Subject, 60), r, f}
		if withMailbox {
			row = append(row, m.Mailbox)
		}
		t.AddRow(row...)
	}
	t.Print()
}

// --- list ---

var messagesListCmd = &cobra.Command{
	Use:   "list --mailbox NAME",
	Short: "List messages in a mailbox, newest first",
	Long: `List messages in a mailbox, newest first.

Small mailboxes are read with one bulk call per field; large ones read only
ids in bulk and the page's messages one by one, so a page from a 45k-message
mailbox costs a few seconds. --unread, --flagged, --since and --before each
add one bulk read. --summary reads each listed message's body one at a time
(slow, and can stall Mail on bodies that aren't downloaded).

Results are cached for 5 minutes (meta.cachedAt is set when served from the
cache); amail's own changes clear it. Use --no-cache or --force-refresh.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		p := mail.ListMessagesParams{}
		p.AccountName, _ = f.GetString("account")
		p.MailboxName, _ = f.GetString("mailbox")
		p.Limit, _ = f.GetInt("limit")
		p.Offset, _ = f.GetInt("offset")
		p.UnreadOnly, _ = f.GetBool("unread")
		p.FlaggedOnly, _ = f.GetBool("flagged")
		p.IncludeBody, _ = f.GetBool("summary")
		var err error
		since, _ := f.GetString("since")
		before, _ := f.GetString("before")
		if p.Since, err = parseWhen(since); err != nil {
			return fail(cmd, "messages list", "invalidArgs", err)
		}
		if p.Before, err = parseWhen(before); err != nil {
			return fail(cmd, "messages list", "invalidArgs", err)
		}
		if p.MailboxName == "" {
			return fail(cmd, "messages list", "invalidArgs", errors.New("--mailbox is required"))
		}
		list, cachedAt, err := cachedFetch(cacheKey("msgs-", p), messagesCacheTTL, func() (*mail.MessageList, error) {
			return mail.ListMessages(p)
		})
		if err != nil {
			return fail(cmd, "messages list", "executionFailed", err)
		}
		if isJSON(cmd) {
			if !cachedAt.IsZero() {
				output.PrintCachedJSON("messages list", list, cachedAt, prettyFlag)
			} else {
				output.PrintJSON("messages list", list, prettyFlag)
			}
			return nil
		}
		fmt.Printf("%s/%s: %d of %d matching (%d total), offset %d", list.Account, list.Mailbox, len(list.Messages), list.Matched, list.Total, list.Offset)
		if !cachedAt.IsZero() {
			fmt.Printf(" [cached %s]", cachedAt.Local().Format("15:04:05"))
		}
		fmt.Print("\n\n")
		if p.IncludeBody {
			printSummaryTable(list.Messages)
		} else {
			printMessageTable(list.Messages, false)
		}
		return nil
	},
}

// --- show ---

var messagesShowCmd = &cobra.Command{
	Use:     "show ID",
	Aliases: []string{"read"},
	Short:   "Show one message with headers, attachments and body",
	Long: `Show one message by numeric id. The body is plain text rendered locally
from the HTML part when there is one (remote content is never fetched);
--mail-text uses Mail's own text instead.

An RFC Message-ID also works if you give the --mailbox it is in.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		p := mail.ShowParams{ID: args[0]}
		p.AccountName, _ = f.GetString("account")
		p.MailboxName, _ = f.GetString("mailbox")
		p.NoBody, _ = f.GetBool("no-body")
		p.MailText, _ = f.GetBool("mail-text")
		m, err := mail.ShowMessage(p)
		if err != nil {
			return fail(cmd, "messages show", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("messages show", m, prettyFlag)
			return nil
		}
		fmt.Printf("ID:       %d\n", m.ID)
		fmt.Printf("From:     %s\n", m.Sender)
		if len(m.To) > 0 {
			fmt.Printf("To:       %s\n", strings.Join(m.To, ", "))
		}
		if len(m.CC) > 0 {
			fmt.Printf("Cc:       %s\n", strings.Join(m.CC, ", "))
		}
		fmt.Printf("Subject:  %s\n", m.Subject)
		fmt.Printf("Date:     %s\n", shortDate(m.DateReceived))
		fmt.Printf("Mailbox:  %s/%s\n", m.Account, m.Mailbox)
		flag := yesNo(m.Flagged)
		if m.FlagColor != "" {
			flag += " (" + m.FlagColor + ")"
		}
		fmt.Printf("Read:     %s  Flagged: %s\n", yesNo(m.Read), flag)
		fmt.Printf("Msg-ID:   %s\n", m.MessageID)
		for _, a := range m.Attachments {
			fmt.Printf("Attach:   %d. %s (%s, %d bytes)\n", a.Index, a.Name, a.MimeType, a.Size)
		}
		if !p.NoBody {
			fmt.Println()
			fmt.Println(m.Body)
		}
		return nil
	},
}

// --- open ---

var messagesOpenCmd = &cobra.Command{
	Use:   "open ID",
	Short: "Open a message in a Mail.app viewer window",
	Long:  "Open a message in Mail.app by numeric id or RFC Message-ID.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := mail.OpenMessage(args[0]); err != nil {
			return fail(cmd, "messages open", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("messages open", map[string]string{"id": args[0], "status": "opened"}, prettyFlag)
			return nil
		}
		fmt.Println("Opened in Mail.app")
		return nil
	},
}

// --- search ---

var messagesSearchCmd = &cobra.Command{
	Use:   "search",
	Short: "Bounded search by sender, subject, date and (opt-in) body",
	Long: `Search messages. Every search is bounded and says when it was cut short
("truncated" and "truncatedReasons" in JSON):

  --timeout     overall time budget (default 60s); results so far are kept
  --max-scan    newest messages examined per mailbox (default 20000; 0 = all)
  --limit       results returned (default 25), newest first
  --body-limit  bodies read per mailbox for --query (default 200)

--ids-only skips the per-result reads (read/flagged/messageId) and builds
rows from bulk columns, so it can select thousands of messages quickly, e.g.
to feed "amail messages delete -". Pair it with --limit 0 to take every
match within the other bounds (at most 50000).


--from, --subject, --since, --before and --unread read whole columns in
bulk (~0.1 ms per message each) and match in amail, case-insensitively.

--query matches subject and sender the same way. To also search message
bodies add --body: bodies are read one message at a time, newest first, and
body search needs --mailbox (or --all-mailboxes) because it can stall Mail.

Without --mailbox, every mailbox except Trash, Junk, Sent, Drafts and All
Mail is searched, INBOX first.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		p := mail.SearchParams{}
		p.AccountName, _ = f.GetString("account")
		p.Mailboxes, _ = f.GetStringArray("mailbox")
		p.From, _ = f.GetString("from")
		p.Subject, _ = f.GetString("subject")
		p.Query, _ = f.GetString("query")
		p.Body, _ = f.GetBool("body")
		p.UnreadOnly, _ = f.GetBool("unread")
		p.Limit, _ = f.GetInt("limit")
		p.IdsOnly, _ = f.GetBool("ids-only")
		p.NotFlagged, _ = f.GetBool("not-flagged")
		p.NotReplied, _ = f.GetBool("not-replied")
		p.MaxScan, _ = f.GetInt("max-scan")
		p.BodyLimit, _ = f.GetInt("body-limit")
		p.Timeout, _ = f.GetDuration("timeout")
		allBoxes, _ := f.GetBool("all-mailboxes")
		summary, _ := f.GetBool("summary")
		var err error
		since, _ := f.GetString("since")
		before, _ := f.GetString("before")
		if p.Since, err = parseWhen(since); err != nil {
			return fail(cmd, "messages search", "invalidArgs", err)
		}
		if p.Before, err = parseWhen(before); err != nil {
			return fail(cmd, "messages search", "invalidArgs", err)
		}
		if p.Body && p.Query == "" {
			return fail(cmd, "messages search", "invalidArgs", errors.New("--body needs --query"))
		}
		if p.Body && len(p.Mailboxes) == 0 && !allBoxes {
			return fail(cmd, "messages search", "invalidArgs", errors.New("body search reads messages one by one and can stall Mail; give --mailbox NAME (repeatable), or --all-mailboxes to accept the risk"))
		}
		stderr := cmd.ErrOrStderr()
		res, err := mail.SearchMessages(p, func(s string) { fmt.Fprintln(stderr, "  "+s) })
		if err != nil {
			return fail(cmd, "messages search", "executionFailed", err)
		}
		if summary && len(res.Results) > 0 {
			for i := range res.Results {
				if m, err := mail.ShowMessage(mail.ShowParams{ID: strconv.FormatInt(res.Results[i].ID, 10)}); err == nil {
					res.Results[i].Body = m.Body
				}
			}
		}
		if isJSON(cmd) {
			output.PrintJSON("messages search", res, prettyFlag)
			return nil
		}
		for _, w := range res.Warnings {
			fmt.Fprintln(stderr, "warning: "+w)
		}
		fmt.Printf("%d result(s)\n", len(res.Results))
		if res.Truncated {
			fmt.Printf("TRUNCATED: %s\n", strings.Join(res.TruncatedReasons, "; "))
		}
		fmt.Println()
		if summary {
			printSummaryTable(res.Results)
		} else {
			printMessageTable(res.Results, true)
		}
		return nil
	},
}

// printSummaryTable prints messages as a two-line-per-message summary table.
func printSummaryTable(msgs []mail.Message) {
	const idWidth = 7
	const subjectWidth = 45
	const dateWidth = 16
	const summaryWidth = 72

	header := fmt.Sprintf("%-*s  %-*s  %-*s  %s", idWidth, "ID", subjectWidth, "SUBJECT", dateWidth, "DATE", "SUMMARY")
	fmt.Println(header)
	fmt.Println(strings.Repeat("-", len(header)))

	indent := strings.Repeat(" ", idWidth+2+subjectWidth+2+dateWidth+2)
	for _, m := range msgs {
		line1, line2 := mail.Summarize(m.Body, summaryWidth)
		fmt.Printf("%-*d  %-*s  %-*s  %s\n", idWidth, m.ID, subjectWidth, truncate(m.Subject, subjectWidth), dateWidth, shortDate(m.DateReceived), line1)
		if line2 != "" {
			fmt.Printf("%s%s\n", indent, line2)
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// --- mutations ---

// readIDs takes ids from args; a single "-" reads whitespace-separated ids
// from stdin.
func readIDs(args []string) ([]string, error) {
	if len(args) == 1 && args[0] == "-" {
		var ids []string
		sc := bufio.NewScanner(os.Stdin)
		sc.Split(bufio.ScanWords)
		for sc.Scan() {
			ids = append(ids, sc.Text())
		}
		return ids, sc.Err()
	}
	if len(args) == 0 {
		return nil, errors.New("give one or more message ids (or - to read them from stdin)")
	}
	return args, nil
}

func runMutation(cmd *cobra.Command, command string, p mail.MutateParams, verb string) error {
	stderr := cmd.ErrOrStderr()
	s, err := mail.MutateMessages(p, func(line string) { fmt.Fprintln(stderr, "  "+line) })
	if err != nil {
		return fail(cmd, command, "executionFailed", err)
	}
	if !p.DryRun && s.OK > 0 {
		invalidateMessageCaches()
	}
	if isJSON(cmd) {
		if e := s.Err(); e != nil {
			output.PrintFailure(command, "partialFailure", e.Error(), s, prettyFlag)
			return nil
		}
		output.PrintJSON(command, s, prettyFlag)
		return nil
	}
	t := output.NewTable("ID", "STATUS", "MAILBOX", "SUBJECT", "NOTE")
	for _, r := range s.Results {
		note := r.Error
		if r.To != "" && note == "" {
			note = "→ " + r.To
		}
		t.AddRow(strconv.FormatInt(r.ID, 10), r.Status, r.Mailbox, truncate(r.Subject, 50), note)
	}
	t.Print()
	prefix := ""
	if p.DryRun {
		prefix = "dry run: would have "
	}
	fmt.Printf("\n%s%s %d; %d missing, %d failed, %d skipped\n", prefix, verb, s.OK, s.Missing, s.Failed, s.Skipped)
	if e := s.Err(); e != nil {
		os.Exit(1)
	}
	return nil
}

func mutationCmd(use, short, long, action, verb string, setup func(*cobra.Command), build func(*cobra.Command, *mail.MutateParams) error) *cobra.Command {
	c := &cobra.Command{
		Use:   use,
		Short: short,
		Long: long + `

Ids may come from any mailboxes and accounts; all are handled in one call.
Pass - to read ids from stdin. JSON output has a per-message status (ok,
missing, failed, skipped) and counts; ok is false if any failed.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			command := "messages " + strings.Fields(use)[0]
			ids, err := readIDs(args)
			if err != nil {
				return fail(cmd, command, "invalidArgs", err)
			}
			p := mail.MutateParams{IDs: ids, Action: action}
			p.DryRun, _ = cmd.Flags().GetBool("dry-run")
			if build != nil {
				if err := build(cmd, &p); err != nil {
					return fail(cmd, command, "invalidArgs", err)
				}
			}
			return runMutation(cmd, command, p, verb)
		},
	}
	c.Flags().Bool("dry-run", false, "resolve the ids and report what would change, without changing anything")
	if setup != nil {
		setup(c)
	}
	return c
}

var messagesMarkCmd = mutationCmd("mark ID...", "Mark messages read (or --unread)", "Mark messages read, or unread with --unread.", "read", "marked",
	func(c *cobra.Command) { c.Flags().Bool("unread", false, "mark unread instead") },
	func(c *cobra.Command, p *mail.MutateParams) error {
		if u, _ := c.Flags().GetBool("unread"); u {
			p.Action = "unread"
		}
		return nil
	})

var messagesFlagCmd = mutationCmd("flag ID...", "Flag messages (optionally with a colour), or --clear", "Flag messages, with --color for a coloured flag, or remove flags with --clear.", "flag", "changed",
	func(c *cobra.Command) {
		c.Flags().String("color", "", "flag colour: "+strings.Join(mail.FlagColors, ", "))
		c.Flags().Bool("clear", false, "remove the flag")
	},
	func(c *cobra.Command, p *mail.MutateParams) error {
		p.Color, _ = c.Flags().GetString("color")
		if clr, _ := c.Flags().GetBool("clear"); clr {
			if p.Color != "" {
				return errors.New("--clear and --color conflict")
			}
			p.Action = "unflag"
		}
		return nil
	})

var messagesMoveCmd = mutationCmd("move ID... --to MAILBOX", "Move messages to a mailbox", "Move messages to a mailbox in each message's own account (or --to-account). Moved messages get new ids.", "move", "moved",
	func(c *cobra.Command) {
		c.Flags().String("to", "", "destination mailbox (required)")
		c.Flags().String("to-account", "", "destination account (default: each message's own)")
	},
	func(c *cobra.Command, p *mail.MutateParams) error {
		p.Target, _ = c.Flags().GetString("to")
		p.TargetAccount, _ = c.Flags().GetString("to-account")
		if p.Target == "" {
			return errors.New("--to is required")
		}
		return nil
	})

var messagesArchiveCmd = mutationCmd("archive ID...", "Move messages to their account's Archive mailbox", "Move messages to the mailbox named Archive in each message's account. Archived messages get new ids.", "archive", "archived", nil, nil)

var messagesDeleteCmd = mutationCmd("delete ID...", "Move messages to Trash", "Delete messages (Mail moves them to Trash; deleting from Trash is permanent). Deleted messages get new ids.", "delete", "deleted", nil, nil)

func init() {
	lf := messagesListCmd.Flags()
	lf.String("account", "", "account holding the mailbox (needed only if the name exists in several accounts)")
	lf.String("mailbox", "", "mailbox name (required)")
	lf.Int("limit", 25, "max messages to return (0 = all)")
	lf.Int("offset", 0, "skip this many matching messages (paging)")
	lf.Bool("unread", false, "only unread messages")
	lf.Bool("flagged", false, "only flagged messages")
	lf.String("since", "", "received on/after: YYYY-MM-DD, RFC 3339, or 36h/7d/2w ago")
	lf.String("before", "", "received before: same formats as --since")
	lf.Bool("summary", false, "read each listed body and show a 2-line preview (slow)")

	sf := messagesShowCmd.Flags()
	sf.String("mailbox", "", "mailbox to look in when ID is an RFC Message-ID")
	sf.String("account", "", "account for --mailbox")
	sf.Bool("no-body", false, "skip the body (fast; avoids body downloads)")
	sf.Bool("mail-text", false, "use Mail's text rendering instead of amail's HTML-to-text")

	qf := messagesSearchCmd.Flags()
	qf.String("from", "", "sender contains")
	qf.String("subject", "", "subject contains")
	qf.String("query", "", "subject or sender contains (with --body, also the body)")
	qf.Bool("body", false, "also search bodies for --query (needs --mailbox or --all-mailboxes)")
	qf.String("account", "", "only this account")
	qf.StringArray("mailbox", nil, "search only this mailbox (repeatable)")
	qf.Bool("all-mailboxes", false, "allow --body without --mailbox")
	qf.String("since", "", "received on/after: YYYY-MM-DD, RFC 3339, or 36h/7d/2w ago")
	qf.String("before", "", "received before: same formats as --since")
	qf.Bool("unread", false, "only unread messages")
	qf.Int("limit", 25, "max results, newest first (0 = no limit; use with --ids-only)")
	qf.Bool("not-flagged", false, "skip flagged messages")
	qf.Bool("not-replied", false, "skip messages you replied to")
	qf.Bool("ids-only", false, "build results from bulk columns only (id, sender, subject, date): fast for selecting thousands of messages")
	qf.Int("max-scan", 20000, "newest messages examined per mailbox (0 = all)")
	qf.Int("body-limit", 200, "max bodies read per mailbox for --body")
	qf.Duration("timeout", 60*time.Second, "overall time budget")
	qf.Bool("summary", false, "read each result's body and show a 2-line preview (slow)")

	messagesCmd.AddCommand(messagesListCmd, messagesShowCmd, messagesOpenCmd, messagesSearchCmd,
		messagesMarkCmd, messagesFlagCmd, messagesMoveCmd, messagesArchiveCmd, messagesDeleteCmd)
	rootCmd.AddCommand(messagesCmd)
}
