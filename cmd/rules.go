package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var rulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "List, inspect, edit and apply Mail.app rules",
	Long: `List, inspect, edit and apply Mail.app rules.

Rules are addressed by exact name. Mail allows duplicate names; amail refuses
to change a rule whose name is not unique. Changes take effect immediately in
Mail. amail never sets forward, redirect, reply or run-script actions.`,
}

// fail prints an error envelope (JSON) or message (TTY) and exits 1.
func fail(cmd *cobra.Command, command, code string, err error) error {
	output.PrintError(command, code, err.Error(), prettyFlag)
	return nil
}

// --- shared formatting ---

func formatRuleCondition(c mail.RuleCondition) string {
	t := mail.ShortRuleType(c.RuleType)
	if c.Header != "" {
		t = "header:" + c.Header
	}
	q := mail.ShortQualifier(c.Qualifier)
	if q == "none" {
		return t
	}
	return t + " " + q + " " + c.Expression
}

func formatRuleAction(a mail.RuleActions) string {
	var parts []string
	if a.MoveToMailbox != "" {
		parts = append(parts, "move: "+a.MoveToMailbox)
	}
	if a.CopyToMailbox != "" {
		parts = append(parts, "copy: "+a.CopyToMailbox)
	}
	if a.DeleteMessage {
		parts = append(parts, "delete")
	}
	if a.MarkRead {
		parts = append(parts, "mark-read")
	}
	if a.MarkFlagged {
		if a.FlagColor != "" {
			parts = append(parts, "flag: "+a.FlagColor)
		} else {
			parts = append(parts, "flag")
		}
	}
	if a.Color != "" {
		parts = append(parts, "color: "+a.Color)
	}
	if a.ForwardTo != "" {
		parts = append(parts, "forward: "+a.ForwardTo)
	}
	if a.RedirectTo != "" {
		parts = append(parts, "redirect: "+a.RedirectTo)
	}
	if a.ReplyText != "" {
		parts = append(parts, "reply")
	}
	if a.RunScript != "" {
		parts = append(parts, "run-script")
	}
	if a.PlaySound != "" {
		parts = append(parts, "sound: "+a.PlaySound)
	}
	if len(parts) == 0 {
		return "(no action)"
	}
	return strings.Join(parts, ", ")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func matchWord(all bool) string {
	if all {
		return "all"
	}
	return "any"
}

func printRule(r *mail.Rule) {
	fmt.Printf("Rule:     %s (position %d)\n", r.Name, r.Position)
	fmt.Printf("Enabled:  %s\n", yesNo(r.Enabled))
	fmt.Printf("Match:    %s of %d condition(s)\n", matchWord(r.AllConditionsMustBeMet), len(r.Conditions))
	fmt.Printf("Actions:  %s\n", formatRuleAction(r.Actions))
	fmt.Printf("Stop:     %s\n", yesNo(r.StopEvaluatingRules))
	fmt.Println()
	t := output.NewTable("#", "TYPE", "QUALIFIER", "EXPRESSION")
	for _, c := range r.Conditions {
		typ := mail.ShortRuleType(c.RuleType)
		if c.Header != "" {
			typ = "header:" + c.Header
		}
		t.AddRow(strconv.Itoa(c.Index), typ, mail.ShortQualifier(c.Qualifier), c.Expression)
	}
	t.Print()
}

// emitRule prints a rule as JSON or as a short confirmation line.
func emitRule(cmd *cobra.Command, command string, r *mail.Rule, msg string) error {
	if isJSON(cmd) {
		output.PrintJSON(command, r, prettyFlag)
		return nil
	}
	fmt.Println(msg)
	return nil
}

// --- action flags shared by create and set-actions ---

func addActionFlags(c *cobra.Command) {
	f := c.Flags()
	f.String("move", "", "move matching messages to this mailbox")
	f.String("move-account", "", "account holding the --move mailbox (needed only if the name exists in several accounts)")
	f.Bool("no-move", false, "remove the move action")
	f.String("copy", "", "copy matching messages to this mailbox")
	f.String("copy-account", "", "account holding the --copy mailbox")
	f.Bool("no-copy", false, "remove the copy action")
	f.Bool("mark-read", false, "mark matching messages read (--mark-read=false to remove)")
	f.String("flag", "", "flag matching messages with a colour: "+strings.Join(mail.FlagColors, ", ")+" (none removes)")
	f.Bool("delete", false, "move matching messages to Trash (--delete=false to remove)")
	f.String("color", "", "colour matching messages in the list: "+strings.Join(mail.MessageColors, ", "))
	f.Bool("color-text", false, "with --color, colour the text instead of the background")
	f.Bool("stop", false, "stop evaluating further rules after this one matches (--stop=false to remove)")
}

func readActionFlags(c *cobra.Command) (mail.ActionChanges, error) {
	var a mail.ActionChanges
	f := c.Flags()
	str := func(name string) *string {
		if !f.Changed(name) {
			return nil
		}
		v, _ := f.GetString(name)
		return &v
	}
	boolean := func(name string) *bool {
		if !f.Changed(name) {
			return nil
		}
		v, _ := f.GetBool(name)
		return &v
	}
	empty := ""
	a.Move = str("move")
	if a.Move != nil && *a.Move == "" {
		return a, fmt.Errorf("--move needs a mailbox name (use --no-move to remove the action)")
	}
	if v := boolean("no-move"); v != nil && *v {
		if a.Move != nil {
			return a, fmt.Errorf("--move and --no-move conflict")
		}
		a.Move = &empty
	}
	a.MoveAccount, _ = f.GetString("move-account")
	a.Copy = str("copy")
	if a.Copy != nil && *a.Copy == "" {
		return a, fmt.Errorf("--copy needs a mailbox name (use --no-copy to remove the action)")
	}
	if v := boolean("no-copy"); v != nil && *v {
		if a.Copy != nil {
			return a, fmt.Errorf("--copy and --no-copy conflict")
		}
		a.Copy = &empty
	}
	a.CopyAccount, _ = f.GetString("copy-account")
	a.MarkRead = boolean("mark-read")
	a.Flag = str("flag")
	a.Delete = boolean("delete")
	a.Color = str("color")
	a.ColorText = boolean("color-text")
	a.Stop = boolean("stop")
	return a, a.Validate()
}

// parseConditionArg parses "type:qualifier:expression" (qualifier and
// expression may be empty for types such as every and junk).
func parseConditionArg(s string) (mail.ConditionSpec, error) {
	parts := strings.SplitN(s, ":", 3)
	if len(parts) == 1 {
		return mail.ConditionSpec{Type: parts[0]}, nil
	}
	if len(parts) != 3 {
		return mail.ConditionSpec{}, fmt.Errorf("condition %q: want type:qualifier:expression, e.g. from:ends-with:example.com", s)
	}
	return mail.ConditionSpec{Type: parts[0], Qualifier: parts[1], Expression: parts[2]}, nil
}

func addConditionFlags(c *cobra.Command, typeDefault, qualDefault string) {
	c.Flags().String("type", typeDefault, "condition type: from, to, cc, to-or-cc, subject, any-recipient, header, every, junk, body, account")
	c.Flags().String("qualifier", qualDefault, "qualifier: contains, not-contains, begins-with, ends-with, equals")
	c.Flags().String("expression", "", "value to match")
	c.Flags().String("header", "", "header name, for --type header")
}

func readConditionFlags(c *cobra.Command) mail.ConditionSpec {
	t, _ := c.Flags().GetString("type")
	q, _ := c.Flags().GetString("qualifier")
	e, _ := c.Flags().GetString("expression")
	h, _ := c.Flags().GetString("header")
	return mail.ConditionSpec{Type: t, Qualifier: q, Expression: e, Header: h}
}

// --- list / show ---

var rulesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all rules with conditions and actions",
	RunE: func(cmd *cobra.Command, args []string) error {
		rules, err := mail.ListRules()
		if err != nil {
			return fail(cmd, "rules list", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules list", rules, prettyFlag)
			return nil
		}
		fmt.Printf("%d rule(s)\n\n", len(rules))
		t := output.NewTable("#", "NAME", "EN", "MATCH", "N", "CONDITION(S)", "ACTION")
		for _, r := range rules {
			action := formatRuleAction(r.Actions)
			if r.StopEvaluatingRules {
				action += ", stop"
			}
			n := strconv.Itoa(len(r.Conditions))
			pos := strconv.Itoa(r.Position)
			if len(r.Conditions) == 0 {
				t.AddRow(pos, r.Name, yesNo(r.Enabled), matchWord(r.AllConditionsMustBeMet), n, "(no conditions)", action)
				continue
			}
			for i, c := range r.Conditions {
				label := fmt.Sprintf("%d. %s", c.Index, formatRuleCondition(c))
				if i == 0 {
					t.AddRow(pos, r.Name, yesNo(r.Enabled), matchWord(r.AllConditionsMustBeMet), n, label, action)
				} else {
					t.AddRow("", "", "", "", "", label, "")
				}
			}
		}
		t.Print()
		return nil
	},
}

var rulesShowCmd = &cobra.Command{
	Use:   "show NAME",
	Short: "Show one rule with numbered conditions",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		r, err := mail.ShowRule(args[0])
		if err != nil {
			return fail(cmd, "rules show", "notFound", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules show", r, prettyFlag)
			return nil
		}
		printRule(r)
		return nil
	},
}

// --- create / delete / enable / disable / rename / set-match / set-actions ---

var rulesCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a rule (conditions + one or more actions)",
	Long: `Create a rule. Give one condition with --type/--qualifier/--expression,
and/or several with repeatable --condition type:qualifier:expression.
At least one action is required. The rule is built disabled and enabled
last (unless --disabled), so a half-made rule never acts on new mail.

Example:
  amail rules create --name receipts --expression shop.example \
    --condition subject:contains:receipt --all --move Purchases --mark-read`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		all, _ := cmd.Flags().GetBool("all")
		disabled, _ := cmd.Flags().GetBool("disabled")
		condArgs, _ := cmd.Flags().GetStringArray("condition")

		var conds []mail.ConditionSpec
		if e, _ := cmd.Flags().GetString("expression"); e != "" || cmd.Flags().Changed("type") {
			conds = append(conds, readConditionFlags(cmd))
		}
		for _, s := range condArgs {
			c, err := parseConditionArg(s)
			if err != nil {
				return fail(cmd, "rules create", "invalidArgs", err)
			}
			conds = append(conds, c)
		}
		actions, err := readActionFlags(cmd)
		if err != nil {
			return fail(cmd, "rules create", "invalidArgs", err)
		}
		// --account is the old name for the move destination's account.
		if acc, _ := cmd.Flags().GetString("account"); acc != "" && actions.MoveAccount == "" {
			actions.MoveAccount = acc
		}
		r, err := mail.CreateRule(mail.CreateRuleParams{
			Name: name, Enabled: !disabled, MatchAll: all, Conditions: conds, Actions: actions,
		})
		if err != nil {
			return fail(cmd, "rules create", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules create", r, prettyFlag)
			return nil
		}
		fmt.Printf("Created rule %q.\n\n", r.Name)
		printRule(r)
		return nil
	},
}

var rulesDeleteCmd = &cobra.Command{
	Use:   "delete NAME",
	Short: "Delete a rule (prints its definition so it can be recreated)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		r, err := mail.DeleteRule(args[0])
		if err != nil {
			return fail(cmd, "rules delete", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules delete", r, prettyFlag)
			return nil
		}
		fmt.Printf("Deleted rule %q. It was:\n\n", r.Name)
		printRule(r)
		return nil
	},
}

func enableCmd(enabled bool) *cobra.Command {
	use, verb := "disable NAME", "Disabled"
	if enabled {
		use, verb = "enable NAME", "Enabled"
	}
	command := "rules " + strings.Fields(use)[0]
	return &cobra.Command{
		Use:   use,
		Short: verb[:len(verb)-1] + " a rule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := mail.SetRuleEnabled(args[0], enabled)
			if err != nil {
				return fail(cmd, command, "executionFailed", err)
			}
			return emitRule(cmd, command, r, fmt.Sprintf("%s rule %q.", verb, r.Name))
		},
	}
}

var rulesRenameCmd = &cobra.Command{
	Use:   "rename OLD NEW",
	Short: "Rename a rule",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		r, err := mail.RenameRule(args[0], args[1])
		if err != nil {
			return fail(cmd, "rules rename", "executionFailed", err)
		}
		return emitRule(cmd, "rules rename", r, fmt.Sprintf("Renamed rule %q to %q.", args[0], r.Name))
	},
}

var rulesSetMatchCmd = &cobra.Command{
	Use:   "set-match NAME (--all | --any)",
	Short: "Require all conditions (--all) or any condition (--any)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		anyFlag, _ := cmd.Flags().GetBool("any")
		if all == anyFlag {
			return fail(cmd, "rules set-match", "invalidArgs", fmt.Errorf("give exactly one of --all or --any"))
		}
		r, err := mail.SetRuleMatch(args[0], all)
		if err != nil {
			return fail(cmd, "rules set-match", "executionFailed", err)
		}
		return emitRule(cmd, "rules set-match", r, fmt.Sprintf("Rule %q now matches %s of its conditions.", r.Name, matchWord(all)))
	},
}

var rulesSetActionsCmd = &cobra.Command{
	Use:   "set-actions NAME [action flags]",
	Short: "Change a rule's actions; flags not given are left unchanged",
	Long: `Change a rule's actions. Only the flags you give change anything.

  --move MAILBOX / --no-move     --copy MAILBOX / --no-copy
  --mark-read[=false]            --flag COLOUR|none
  --delete[=false]               --color COLOUR|none [--color-text]
  --stop[=false]

Example: amail rules set-actions newsletters --mark-read --flag none`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, err := readActionFlags(cmd)
		if err != nil {
			return fail(cmd, "rules set-actions", "invalidArgs", err)
		}
		r, err := mail.SetRuleActions(args[0], a)
		if err != nil {
			return fail(cmd, "rules set-actions", "executionFailed", err)
		}
		return emitRule(cmd, "rules set-actions", r, fmt.Sprintf("Rule %q actions: %s", r.Name, formatRuleAction(r.Actions)))
	},
}

// --- conditions ---

var rulesAddConditionCmd = &cobra.Command{
	Use:   "add-condition",
	Short: "Add a condition to a rule (skips exact duplicates)",
	Long: fmt.Sprintf(`Add a condition to a rule. An identical condition already on the rule
(or, with --overflow, on any numbered sibling) is reported, not duplicated.

Rules are kept to %d conditions (--max-conditions). When the rule is full,
--overflow adds to the first sibling with room (name2, name3, ...) or creates
the next one with the same match mode and actions.`, mail.MaxConditionsPerRule),
	RunE: func(cmd *cobra.Command, args []string) error {
		ruleName, _ := cmd.Flags().GetString("rule")
		overflow, _ := cmd.Flags().GetBool("overflow")
		limit, _ := cmd.Flags().GetInt("max-conditions")
		res, err := mail.AddRuleCondition(mail.AddConditionParams{
			RuleName:  ruleName,
			Condition: readConditionFlags(cmd),
			Overflow:  overflow,
			Limit:     limit,
		})
		if err != nil {
			return fail(cmd, "rules add-condition", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules add-condition", res, prettyFlag)
			return nil
		}
		c := readConditionFlags(cmd)
		switch {
		case res.AlreadyPresent:
			fmt.Printf("Already present in rule %q: %s %s %s\n", res.Rule, c.Type, c.Qualifier, c.Expression)
		case res.CreatedRule:
			fmt.Printf("Rule %q was full; created %q with: %s %s %s\n", ruleName, res.Rule, c.Type, c.Qualifier, c.Expression)
		default:
			fmt.Printf("Added to rule %q (%d conditions): %s %s %s\n", res.Rule, res.ConditionCount, c.Type, c.Qualifier, c.Expression)
		}
		return nil
	},
}

var rulesRemoveConditionCmd = &cobra.Command{
	Use:   "remove-condition NAME (--index N | --type T --qualifier Q --expression E)",
	Short: "Remove one condition from a rule",
	Long: `Remove one condition, chosen by its number in "rules show NAME" (--index)
or by exact type, qualifier and expression. With --index and --expression
together, the condition at that index must match or nothing is removed.
The last condition of a rule is never removed; delete the rule instead.

Deleting a condition through scripting crashes Mail 16, so amail rebuilds
the rule instead: a copy without that condition replaces it, keeping name,
match mode, enabled state and actions. The rebuilt rule moves to the end of
Mail's rule list. Rules that forward, redirect, reply or run a script are
refused.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		idx, _ := cmd.Flags().GetInt("index")
		p := mail.RemoveConditionParams{RuleName: args[0], Index: idx}
		if e, _ := cmd.Flags().GetString("expression"); e != "" || cmd.Flags().Changed("type") {
			c := readConditionFlags(cmd)
			p.Match = &c
		}
		res, err := mail.RemoveRuleCondition(p)
		if err != nil {
			return fail(cmd, "rules remove-condition", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules remove-condition", res, prettyFlag)
			return nil
		}
		fmt.Printf("Removed from rule %q: %s (%d conditions left)\n", res.Rule, formatRuleCondition(res.Removed), res.ConditionCount)
		if res.NewPosition != res.OldPosition {
			fmt.Printf("The rule was rebuilt and moved from position %d to %d (last).\n", res.OldPosition, res.NewPosition)
		}
		return nil
	},
}

// --- apply ---

var rulesApplyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Apply a rule to a mailbox, or preview matches with --dry-run",
	Long: `Apply rules to a mailbox.

--rule NAME evaluates that rule's conditions in amail (bulk reads of sender,
subject and junk status; recipients only where needed) and performs its move,
copy, delete, mark-read, flag and colour actions on the matches. Forward,
redirect, reply, script and sound actions are never performed.

--dry-run reports what would match without acting. Without --rule it reports
every enabled rule, in Mail's order, honouring "stop evaluating rules".

Without --rule or --dry-run, Mail runs all enabled rules itself in batches
(perform mail action); this is slow on large mailboxes.

Conditions amail can't evaluate (body, arbitrary header, contacts, VIP, ...)
are reported. A rule that requires all conditions and has one of those is
"undetermined" and won't be applied.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		mailboxName, _ := cmd.Flags().GetString("mailbox")
		accountName, _ := cmd.Flags().GetString("account")
		ruleName, _ := cmd.Flags().GetString("rule")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		batchSize, _ := cmd.Flags().GetInt("batch-size")
		maxScan, _ := cmd.Flags().GetInt("max-scan")
		recipLimit, _ := cmd.Flags().GetInt("recipient-limit")
		show, _ := cmd.Flags().GetInt("show")
		timeout, _ := cmd.Flags().GetDuration("timeout")
		stderr := cmd.ErrOrStderr()

		if ruleName != "" || dryRun {
			res, err := mail.EvaluateRules(mail.EvaluateParams{
				RuleName: ruleName, AccountName: accountName, MailboxName: mailboxName,
				DryRun: dryRun, MaxScan: maxScan, RecipientLimit: recipLimit, ShowLimit: show, Timeout: timeout,
			}, func(s string) { fmt.Fprintln(stderr, "  "+s) })
			if err != nil {
				return fail(cmd, "rules apply", "executionFailed", err)
			}
			if isJSON(cmd) {
				output.PrintJSON("rules apply", res, prettyFlag)
				return nil
			}
			printEvaluateResult(res)
			return nil
		}

		fmt.Fprintf(stderr, "Mail is running all enabled rules on %q (batched; slow on large mailboxes)...\n", mailboxName)
		results, err := mail.ApplyRules(mail.ApplyRulesParams{
			MailboxName: mailboxName, AccountName: accountName, BatchSize: batchSize,
		}, func(account string, batch, total, moved int) {
			fmt.Fprintf(stderr, "  %s: batch %d/%d (%d moved so far)\n", account, batch, total, moved)
		})
		if err != nil {
			return fail(cmd, "rules apply", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("rules apply", results, prettyFlag)
			return nil
		}
		totalMoved := 0
		for _, r := range results {
			totalMoved += r.MovedCount
		}
		fmt.Printf("%d message(s) moved across %d account(s)\n\n", totalMoved, len(results))
		t := output.NewTable("ACCOUNT", "MAILBOX", "BEFORE", "MOVED", "AFTER")
		for _, r := range results {
			t.AddRow(r.Account, r.Mailbox, strconv.Itoa(r.OriginalCount), strconv.Itoa(r.MovedCount), strconv.Itoa(r.FinalCount))
		}
		t.Print()
		return nil
	},
}

func printEvaluateResult(res *mail.EvaluateResult) {
	mode := "Applied"
	if res.DryRun {
		mode = "Dry run"
	}
	fmt.Printf("%s: %s/%s, scanned %d of %d message(s)\n", mode, res.Account, res.Mailbox, res.Scanned, res.Total)
	if res.Truncated {
		fmt.Printf("TRUNCATED: %s\n", res.TruncatedReason)
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "warning: "+w)
	}
	for _, r := range res.Rules {
		und := ""
		if r.Undetermined > 0 {
			und = fmt.Sprintf(", %d undetermined", r.Undetermined)
		}
		fmt.Printf("\n%s (#%d, match %s): %d match(es)%s\n", r.Rule, r.Position, matchWord(r.MatchAll), r.Matched, und)
		if len(r.Matches) > 0 {
			t := output.NewTable("ID", "DATE", "SENDER", "SUBJECT")
			for _, m := range r.Matches {
				date := m.DateReceived
				if len(date) > 10 {
					date = date[:10]
				}
				t.AddRow(strconv.FormatInt(m.ID, 10), date, truncate(m.Sender, 40), truncate(m.Subject, 60))
			}
			t.Print()
			if r.Matched > len(r.Matches) {
				fmt.Printf("... and %d more\n", r.Matched-len(r.Matches))
			}
		}
	}
	if res.Counts != nil {
		fmt.Printf("\nActions: %d ok, %d failed, %d skipped\n", res.Counts.OK, res.Counts.Failed, res.Counts.Skipped)
		for _, a := range res.Applied {
			if a.Status != "ok" {
				fmt.Printf("  %d: %s %s\n", a.ID, a.Status, a.Error)
			}
		}
		if len(res.SkippedActions) > 0 {
			fmt.Printf("Not performed (amail never does these): %s\n", strings.Join(res.SkippedActions, ", "))
		}
	}
}

func init() {
	rulesApplyCmd.Flags().String("mailbox", "INBOX", "mailbox to apply rules to")
	rulesApplyCmd.Flags().String("account", "", "account holding the mailbox (needed only if the name exists in several accounts)")
	rulesApplyCmd.Flags().String("rule", "", "evaluate and apply only this rule")
	rulesApplyCmd.Flags().Bool("dry-run", false, "report matches without acting")
	rulesApplyCmd.Flags().Int("max-scan", 0, "only examine the newest N messages (0 = all)")
	rulesApplyCmd.Flags().Int("recipient-limit", 500, "max per-message recipient lookups for to/cc conditions on large mailboxes")
	rulesApplyCmd.Flags().Int("show", 50, "matches to describe per rule")
	rulesApplyCmd.Flags().Duration("timeout", 2*time.Minute, "time budget; results are marked truncated when reached")
	rulesApplyCmd.Flags().Int("batch-size", 500, "messages per batch (Mail-runs-all-rules mode only)")

	rulesAddConditionCmd.Flags().String("rule", "", "rule to add the condition to (required)")
	addConditionFlags(rulesAddConditionCmd, "from", "ends-with")
	rulesAddConditionCmd.Flags().Bool("overflow", false, fmt.Sprintf("when the rule has %d conditions, use or create a numbered sibling", mail.MaxConditionsPerRule))
	rulesAddConditionCmd.Flags().Int("max-conditions", mail.MaxConditionsPerRule, "conditions per rule before a sibling is needed")
	_ = rulesAddConditionCmd.MarkFlagRequired("rule")

	rulesRemoveConditionCmd.Flags().Int("index", 0, "condition number from rules show")
	addConditionFlags(rulesRemoveConditionCmd, "from", "ends-with")

	rulesCreateCmd.Flags().String("name", "", "name for the new rule (required)")
	addConditionFlags(rulesCreateCmd, "from", "ends-with")
	rulesCreateCmd.Flags().StringArray("condition", nil, "extra condition as type:qualifier:expression (repeatable)")
	rulesCreateCmd.Flags().Bool("all", false, "require all conditions (default: any)")
	rulesCreateCmd.Flags().Bool("disabled", false, "create the rule disabled")
	rulesCreateCmd.Flags().String("account", "", "deprecated alias for --move-account")
	addActionFlags(rulesCreateCmd)
	_ = rulesCreateCmd.MarkFlagRequired("name")

	rulesSetMatchCmd.Flags().Bool("all", false, "all conditions must match")
	rulesSetMatchCmd.Flags().Bool("any", false, "any condition may match")

	addActionFlags(rulesSetActionsCmd)

	rulesCmd.AddCommand(rulesListCmd, rulesShowCmd, rulesCreateCmd, rulesDeleteCmd,
		enableCmd(true), enableCmd(false), rulesRenameCmd, rulesSetMatchCmd, rulesSetActionsCmd,
		rulesAddConditionCmd, rulesRemoveConditionCmd, rulesApplyCmd)
	rootCmd.AddCommand(rulesCmd)
}
