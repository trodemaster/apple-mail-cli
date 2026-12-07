package cmd

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Read-only statistics for cleanup and rule design",
}

var statsSendersCmd = &cobra.Command{
	Use:   "senders",
	Short: "Group messages by sender domain or address, with rule coverage",
	Long: `Group messages by sender domain (default), base domain or address and
report counts, unread, flagged and replied-to counts, first and last dates, which
mailboxes they sit in and which rules' from-conditions match them.

Reads five columns in bulk (45k messages in ~3 s). Without --mailbox it covers every mailbox except Trash, Junk,
Sent, Drafts and All Mail; a mailbox the --timeout budget can't cover is
skipped and reported, and the result is marked truncated. Read-only.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		var p mail.SenderStatsParams
		p.AccountName, _ = f.GetString("account")
		p.Mailboxes, _ = f.GetStringArray("mailbox")
		p.By, _ = f.GetString("by")
		p.Top, _ = f.GetInt("top")
		p.Sort, _ = f.GetString("sort")
		p.Timeout, _ = f.GetDuration("timeout")
		switch p.By {
		case "domain", "base", "address":
		default:
			return fail(cmd, "stats senders", "invalidArgs", fmt.Errorf("--by must be domain, base or address"))
		}
		switch p.Sort {
		case "count", "unread", "stale":
		default:
			return fail(cmd, "stats senders", "invalidArgs", fmt.Errorf("--sort must be count, unread or stale"))
		}
		var err error
		if p.Since, err = parseWhenFlag(cmd, "since"); err != nil {
			return fail(cmd, "stats senders", "invalidArgs", err)
		}
		if p.Before, err = parseWhenFlag(cmd, "before"); err != nil {
			return fail(cmd, "stats senders", "invalidArgs", err)
		}
		res, err := mail.SenderStatistics(p, progressPrinter(cmd))
		if err != nil {
			return fail(cmd, "stats senders", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("stats senders", res, prettyFlag)
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "COUNT\tUNREAD\tREPLIED\tLAST\tSENDER\tMAILBOXES\tRULES")
		for _, g := range res.Groups {
			var rules []string
			for _, r := range g.Rules {
				s := r.Rule
				if !r.Enabled {
					s += "(off)"
				}
				rules = append(rules, s)
			}
			fmt.Fprintf(w, "%d\t%d\t%d\t%s\t%s\t%s\t%s\n", g.Count, g.Unread, g.Replied, dateOnly(g.LastDate),
				truncate(g.Key, 40), truncate(topMailboxes(g.Mailboxes, 3), 40), strings.Join(rules, ","))
		}
		w.Flush()
		fmt.Printf("%d of %d groups shown.\n", len(res.Groups), res.TotalGroups)
		for _, m := range res.Mailboxes {
			if m.Skipped != "" {
				fmt.Printf("Skipped %s (%d messages): %s\n", m.Mailbox, m.Total, m.Skipped)
			}
		}
		return nil
	},
}

var rulesAuditCmd = &cobra.Command{
	Use:   "audit",
	Short: "Check rules for duplicates, conflicts, overlaps and (with --usage) dead conditions",
	Long: `Check every rule without changing anything:

  error    a move destination that no longer resolves; the same condition in
           rules that file to different mailboxes
  warning  duplicate conditions, conditions a broader one in another rule
           already catches (overlap), "ends with" values with no dot or @,
           stray spaces, empty expressions, rules over --max-conditions,
           rules that forward, redirect or reply
  info     disabled rules, conditions made redundant by a broader one with
           the same destination, and with --usage: conditions matching
           nothing in --source or the destination (unused), and messages
           still in --source that a rule would file (unfiled)

--usage bulk-reads sender and subject of --source (default INBOX) and of
each rule's destination mailbox once, within --timeout.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		var p mail.RulesAuditParams
		p.AccountName, _ = f.GetString("account")
		p.Source, _ = f.GetString("source")
		p.Usage, _ = f.GetBool("usage")
		p.MaxConditions, _ = f.GetInt("max-conditions")
		p.Timeout, _ = f.GetDuration("timeout")
		res, err := mail.AuditRules(p, progressPrinter(cmd))
		if err != nil {
			return fail(cmd, "rules audit", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules audit", res, prettyFlag)
			return nil
		}
		for _, fd := range res.Findings {
			fmt.Printf("%-7s  %-14s  %s: %s\n", fd.Severity, fd.Kind, fd.Rule, fd.Message)
		}
		fmt.Printf("\n%d error(s), %d warning(s), %d info across %d rules.\n",
			res.Counts["error"], res.Counts["warning"], res.Counts["info"], len(res.Rules))
		for _, s := range res.SkippedMailboxes {
			fmt.Printf("Usage not counted for %s: %s\n", s.Mailbox, s.Reason)
		}
		return nil
	},
}

func parseWhenFlag(cmd *cobra.Command, name string) (time.Time, error) {
	s, _ := cmd.Flags().GetString(name)
	t, err := parseWhen(s)
	if err != nil {
		return t, fmt.Errorf("--%s: %w", name, err)
	}
	return t, nil
}

// progressPrinter writes script progress to stderr on a terminal only.
func progressPrinter(cmd *cobra.Command) func(string) {
	if isJSON(cmd) {
		return nil
	}
	w := cmd.ErrOrStderr()
	return func(s string) { fmt.Fprintln(w, "  "+s) }
}

func dateOnly(iso string) string {
	if len(iso) >= 10 {
		return iso[:10]
	}
	return iso
}

func topMailboxes(m map[string]int, n int) string {
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range m {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v || list[i].v == list[j].v && list[i].k < list[j].k })
	var parts []string
	for i, e := range list {
		if i == n {
			parts = append(parts, fmt.Sprintf("+%d", len(list)-n))
			break
		}
		parts = append(parts, fmt.Sprintf("%s:%d", e.k, e.v))
	}
	return strings.Join(parts, " ")
}

func init() {
	sf := statsSendersCmd.Flags()
	sf.String("account", "", "account name (default: all)")
	sf.StringArray("mailbox", nil, "mailbox to count (repeatable; default: all but Trash/Junk/Sent/Drafts/All Mail)")
	sf.String("by", "domain", "group by domain, base (registrable domain) or address")
	sf.Int("top", 50, "groups to return (0 = all)")
	sf.String("sort", "count", "order: count (largest first), unread, or stale (oldest last message first)")
	sf.String("since", "", "only messages received on or after (YYYY-MM-DD, RFC3339, or 7d/2w/36h ago)")
	sf.String("before", "", "only messages received before")
	sf.Duration("timeout", 2*time.Minute, "time budget; mailboxes it can't cover are skipped and reported")
	statsCmd.AddCommand(statsSendersCmd)
	rootCmd.AddCommand(statsCmd)

	af := rulesAuditCmd.Flags()
	af.String("account", "", "account for --source (default: each rule's own / the only account)")
	af.String("source", "INBOX", "mailbox rules file messages from, for --usage")
	af.Bool("usage", false, "count matches per from/subject condition in --source and each destination")
	af.Int("max-conditions", mail.MaxConditionsPerRule, "warn about rules with more conditions than this")
	af.Duration("timeout", 3*time.Minute, "time budget for --usage reads")
	rulesCmd.AddCommand(rulesAuditCmd)
}
