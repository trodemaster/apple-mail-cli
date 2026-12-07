package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

func addComposeFlags(c *cobra.Command) {
	c.Flags().StringArray("to", nil, "recipient address (repeatable)")
	c.Flags().StringArray("cc", nil, "CC address (repeatable)")
	c.Flags().StringArray("bcc", nil, "BCC address (repeatable)")
	c.Flags().String("from", "", "sender address (one of your account's addresses; default: Mail's choice)")
	c.Flags().String("subject", "", "subject")
	c.Flags().String("body", "", "plain-text body")
	c.Flags().StringArray("attachment", nil, "file to attach (repeatable)")
}

func readComposeFlags(c *cobra.Command) mail.SendParams {
	f := c.Flags()
	var p mail.SendParams
	p.To, _ = f.GetStringArray("to")
	p.CC, _ = f.GetStringArray("cc")
	p.BCC, _ = f.GetStringArray("bcc")
	p.From, _ = f.GetString("from")
	p.Subject, _ = f.GetString("subject")
	p.Body, _ = f.GetString("body")
	p.Attachments, _ = f.GetStringArray("attachment")
	for i, a := range p.Attachments {
		p.Attachments[i] = expandHome(a)
	}
	return p
}

var draftCmd = &cobra.Command{
	Use:   "draft",
	Short: "Open a filled-in compose window in Mail without sending",
	Long: `Open a new compose window in Mail with recipients, subject, body and
attachments filled in. Nothing is sent: the user reviews the message and
presses Send in Mail. All fields are optional.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := readComposeFlags(cmd)
		if err := mail.Draft(p); err != nil {
			return fail(cmd, "draft", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("draft", map[string]any{"drafted": true, "sent": false, "subject": p.Subject, "to": p.To}, prettyFlag)
			return nil
		}
		fmt.Println("Draft opened in Mail. Review it there and press Send yourself.")
		return nil
	},
}

var sendCmd = &cobra.Command{
	Use:   "send",
	Short: "Compose and immediately send an email (prefer draft)",
	Long: `Compose and immediately send an email through Mail.

Sending can't be undone, so send refuses to run without --confirm-send.
Prefer "amail draft", which opens the message for review instead. Agents
must never run send; they use draft.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if ok, _ := cmd.Flags().GetBool("confirm-send"); !ok {
			return fail(cmd, "send", "invalidArgs", fmt.Errorf("send delivers the message immediately and can't be undone; add --confirm-send to send, or use \"amail draft\" to review it in Mail first"))
		}
		p := readComposeFlags(cmd)
		if p.Subject == "" {
			return fail(cmd, "send", "invalidArgs", fmt.Errorf("--subject is required"))
		}
		if err := mail.Send(p); err != nil {
			return fail(cmd, "send", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("send", map[string]bool{"sent": true}, prettyFlag)
			return nil
		}
		fmt.Println("Message sent.")
		return nil
	},
}

func init() {
	addComposeFlags(draftCmd)
	addComposeFlags(sendCmd)
	sendCmd.Flags().Bool("confirm-send", false, "required: confirm that the message should be sent immediately")
	rootCmd.AddCommand(draftCmd, sendCmd)
}
