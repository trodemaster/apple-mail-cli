package cmd

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

type doctorReport struct {
	MailRunning bool   `json:"mailRunning"`
	Responsive  bool   `json:"responsive"`
	Accounts    int    `json:"accounts"`
	LatencyMs   int64  `json:"latencyMs"`
	Error       string `json:"error,omitempty"`
	Advice      string `json:"advice,omitempty"`
}

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check that Mail.app is running and answering Apple Events",
	Long: `Check Mail.app's health: is it running, and does it answer a trivial
Apple Event (its account count) within --timeout?

A timeout usually means Mail's scripting interface is blocked: a body
download stuck inside content(), or a slow query another process sent.
Mail finishes the query it is working on even after amail gives up.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		timeout, _ := cmd.Flags().GetDuration("timeout")
		r := doctorReport{}
		r.MailRunning = exec.Command("pgrep", "-x", "Mail").Run() == nil
		if !r.MailRunning {
			r.Advice = "Mail.app is not running; open it."
		} else {
			h, err := mail.CheckHealth(timeout)
			if err != nil {
				r.Error = err.Error()
				switch {
				case strings.Contains(r.Error, "timed out") || strings.Contains(r.Error, "-1712"):
					r.Advice = "Mail is not answering. Wait for it to finish its current work, or quit and reopen Mail. If it stays stuck, `sample Mail 1` showing MCMessage content in the stack means a body download is blocking it."
				case strings.Contains(r.Error, "refused") || strings.Contains(r.Error, "-1743"):
					r.Advice = "Automation permission is missing: System Settings > Privacy & Security > Automation, allow amail (or your terminal) to control Mail."
				}
			} else {
				r.Responsive = true
				r.Accounts = h.Accounts
				r.LatencyMs = h.Ms
			}
		}
		if isJSON(cmd) {
			if !r.Responsive {
				output.PrintFailure("doctor", "unhealthy", firstNonEmpty(r.Error, r.Advice), r, prettyFlag)
				return nil
			}
			output.PrintJSON("doctor", r, prettyFlag)
			return nil
		}
		fmt.Printf("Mail running:   %s\n", yesNo(r.MailRunning))
		if r.MailRunning {
			fmt.Printf("Responsive:     %s\n", yesNo(r.Responsive))
		}
		if r.Responsive {
			fmt.Printf("Accounts:       %d (answered in %d ms)\n", r.Accounts, r.LatencyMs)
		}
		if r.Error != "" {
			fmt.Printf("Error:          %s\n", r.Error)
		}
		if r.Advice != "" {
			fmt.Printf("\n%s\n", r.Advice)
		}
		return nil
	},
}

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Ask Mail to check for new mail (all accounts, or --account)",
	RunE: func(cmd *cobra.Command, args []string) error {
		account, _ := cmd.Flags().GetString("account")
		if err := mail.Sync(account); err != nil {
			return fail(cmd, "sync", "executionFailed", err)
		}
		invalidateMessageCaches()
		if isJSON(cmd) {
			output.PrintJSON("sync", map[string]string{"checked": firstNonEmpty(account, "all accounts")}, prettyFlag)
			return nil
		}
		fmt.Println("Mail is checking for new mail.")
		return nil
	},
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func init() {
	doctorCmd.Flags().Duration("timeout", 10*time.Second, "how long to wait for Mail to answer")
	syncCmd.Flags().String("account", "", "only this account")
	rootCmd.AddCommand(doctorCmd, syncCmd)
}
