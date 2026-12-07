package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/trodemaster/apple-mail-cli/internal/mail"
	"github.com/trodemaster/apple-mail-cli/internal/output"
)

var attachmentsCmd = &cobra.Command{
	Use:   "attachments",
	Short: "List and save message attachments",
}

var attachmentsListCmd = &cobra.Command{
	Use:   "list ID",
	Short: "List a message's attachments",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		res, err := mail.ListAttachments(args[0])
		if err != nil {
			return fail(cmd, "attachments list", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("attachments list", res, prettyFlag)
			return nil
		}
		fmt.Printf("%d attachment(s) on %d: %s\n\n", len(res.Attachments), res.ID, res.Subject)
		t := output.NewTable("#", "NAME", "TYPE", "SIZE", "DOWNLOADED")
		for _, a := range res.Attachments {
			t.AddRow(strconv.Itoa(a.Index), a.Name, a.MimeType, strconv.FormatInt(a.Size, 10), yesNo(a.Downloaded))
		}
		t.Print()
		return nil
	},
}

var attachmentsSaveCmd = &cobra.Command{
	Use:   "save ID [NAME|INDEX...] -o PATH",
	Short: "Save attachments to disk",
	Long: `Save attachments of a message. Choose them by name or by number from
"attachments list"; with none given, all are saved.

With one attachment, -o may be a file path or an existing directory. With
several, -o must be a directory. Existing files are never overwritten.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		out, _ := cmd.Flags().GetString("output")
		if out == "" {
			return fail(cmd, "attachments save", "invalidArgs", errors.New("-o PATH is required"))
		}
		out, err := filepath.Abs(expandHome(out))
		if err != nil {
			return fail(cmd, "attachments save", "invalidArgs", err)
		}
		list, err := mail.ListAttachments(args[0])
		if err != nil {
			return fail(cmd, "attachments save", "executionFailed", err)
		}
		var chosen []mail.Attachment
		if len(args) == 1 {
			chosen = list.Attachments
		} else {
			for _, sel := range args[1:] {
				a, ok := pickAttachment(list.Attachments, sel)
				if !ok {
					return fail(cmd, "attachments save", "notFound", fmt.Errorf("no attachment %q on message %s", sel, args[0]))
				}
				chosen = append(chosen, a)
			}
		}
		if len(chosen) == 0 {
			return fail(cmd, "attachments save", "notFound", fmt.Errorf("message %s has no attachments", args[0]))
		}
		st, statErr := os.Stat(out)
		isDir := statErr == nil && st.IsDir()
		if len(chosen) > 1 && !isDir {
			return fail(cmd, "attachments save", "invalidArgs", fmt.Errorf("%s is not an existing directory (needed for %d attachments)", out, len(chosen)))
		}
		var files []mail.AttachmentFile
		for _, a := range chosen {
			path := out
			if isDir {
				path = filepath.Join(out, safeFileName(a.Name, a.Index))
			}
			if _, err := os.Stat(path); err == nil {
				return fail(cmd, "attachments save", "exists", fmt.Errorf("%s already exists", path))
			}
			files = append(files, mail.AttachmentFile{Index: a.Index, Name: a.Name, Path: path})
		}
		res, err := mail.SaveAttachments(args[0], files)
		if err != nil {
			return fail(cmd, "attachments save", "executionFailed", err)
		}
		if isJSON(cmd) {
			output.PrintJSON("attachments save", res, prettyFlag)
			return nil
		}
		for _, f := range res.Saved {
			fmt.Printf("Saved %s\n", f.Path)
		}
		return nil
	},
}

func pickAttachment(list []mail.Attachment, sel string) (mail.Attachment, bool) {
	for _, a := range list {
		if a.Name == sel {
			return a, true
		}
	}
	if n, err := strconv.Atoi(sel); err == nil {
		for _, a := range list {
			if a.Index == n {
				return a, true
			}
		}
	}
	return mail.Attachment{}, false
}

// safeFileName keeps an attachment name from escaping the target directory.
func safeFileName(name string, index int) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == ".." || name == "/" {
		name = fmt.Sprintf("attachment-%d", index)
	}
	return name
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func init() {
	attachmentsSaveCmd.Flags().StringP("output", "o", "", "file or directory to save to (required)")
	attachmentsCmd.AddCommand(attachmentsListCmd, attachmentsSaveCmd)
	rootCmd.AddCommand(attachmentsCmd)
}
