package cmd

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestParseWhen(t *testing.T) {
	d, err := parseWhen("2026-03-04")
	if err != nil || d.Year() != 2026 || d.Month() != 3 || d.Day() != 4 || d.Location() != time.Local {
		t.Fatalf("date: %v %v", d, err)
	}
	r, err := parseWhen("7d")
	if err != nil || time.Since(r) < 7*24*time.Hour-time.Minute || time.Since(r) > 7*24*time.Hour+time.Hour+time.Minute {
		t.Fatalf("7d: %v %v", r, err)
	}
	if z, err := parseWhen(""); err != nil || !z.IsZero() {
		t.Fatalf("empty: %v %v", z, err)
	}
	for _, bad := range []string{"yesterday", "7x", "2026-13-01"} {
		if _, err := parseWhen(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseConditionArg(t *testing.T) {
	c, err := parseConditionArg("subject:contains:a:b")
	if err != nil || c.Type != "subject" || c.Qualifier != "contains" || c.Expression != "a:b" {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err := parseConditionArg("every"); err != nil || c.Type != "every" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := parseConditionArg("from:contains"); err == nil {
		t.Error("two parts accepted")
	}
}

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{
		"a.pdf": "a.pdf", "../../etc/passwd": "passwd", "..": "attachment-3", "": "attachment-3", `x\y.txt`: "y.txt",
	} {
		if got := safeFileName(in, 3); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncate("héllo wörld", 6); got != "héllo…" {
		t.Errorf("got %q", got)
	}
}

// send must refuse without --confirm-send before contacting Mail. The
// refusal exits the process, so the check runs in a child test process.
func TestSendRequiresConfirm(t *testing.T) {
	if os.Getenv("AMAIL_TEST_SEND") == "1" {
		rootCmd.SetArgs([]string{"send", "--to", "a@example.com", "--subject", "x", "--format", "json"})
		_ = rootCmd.Execute()
		os.Exit(0) // reaching here means send did not refuse
	}
	c := exec.Command(os.Args[0], "-test.run=^TestSendRequiresConfirm$")
	c.Env = append(os.Environ(), "AMAIL_TEST_SEND=1")
	out, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--confirm-send") {
		t.Fatalf("send was not refused: err=%v out=%s", err, out)
	}
}
