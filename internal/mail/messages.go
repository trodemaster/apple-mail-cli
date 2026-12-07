package mail

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed js/messages.js
var messagesJS string

func msgOp(params map[string]any, timeout time.Duration, out any) error {
	return RunJXAInto(messagesJS, params, timeout, out)
}

// Message is one message. ID is Mail's numeric id (global across accounts,
// changes when the message moves); MessageID is the RFC 5322 Message-ID.
type Message struct {
	ID           int64    `json:"id"`
	MessageID    string   `json:"messageId"`
	Subject      string   `json:"subject"`
	Sender       string   `json:"sender"`
	DateReceived string   `json:"dateReceived"`
	DateSent     string   `json:"dateSent,omitempty"`
	Read         bool     `json:"read"`
	Flagged      bool     `json:"flagged"`
	FlagColor    string   `json:"flagColor,omitempty"`
	Mailbox      string   `json:"mailbox"`
	Account      string   `json:"account"`
	MatchedIn    string   `json:"matchedIn,omitempty"`
	To           []string `json:"to,omitempty"`
	CC           []string `json:"cc,omitempty"`
	BCC          []string `json:"bcc,omitempty"`
	ReplyTo      string   `json:"replyTo,omitempty"`
	Size         int64    `json:"size,omitempty"`
	InReplyTo    string   `json:"inReplyTo,omitempty"`
	References   []string `json:"references,omitempty"`
	// Body is plain text: rendered locally from the HTML part when there is
	// one (no remote content is fetched), else Mail's own text.
	Body        string       `json:"body,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// rawMessage carries Mail's text and raw source from JXA; the source is
// rendered and dropped so raw MIME never reaches the output.
type rawMessage struct {
	Message
	Content string `json:"content"`
	Source  string `json:"_source"`
}

func (r rawMessage) render(withBody bool) Message {
	m := r.Message
	if withBody {
		m.Body = RenderBody(r.Content, r.Source)
	}
	return m
}

type Attachment struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	MimeType   string `json:"mimeType,omitempty"`
	Size       int64  `json:"size"`
	Downloaded bool   `json:"downloaded"`
}

type ListMessagesParams struct {
	AccountName string
	MailboxName string
	Limit       int
	Offset      int
	UnreadOnly  bool
	FlaggedOnly bool
	Since       time.Time
	Before      time.Time
	IncludeBody bool
}

type MessageList struct {
	Account  string    `json:"account"`
	Mailbox  string    `json:"mailbox"`
	Total    int       `json:"total"`
	Matched  int       `json:"matched"`
	Offset   int       `json:"offset"`
	Strategy string    `json:"strategy"`
	Messages []Message `json:"messages"`
}

func isoOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func ListMessages(p ListMessagesParams) (*MessageList, error) {
	if p.MailboxName == "" {
		return nil, errors.New("--mailbox is required")
	}
	var raw struct {
		MessageList
		Messages []rawMessage `json:"messages"`
	}
	timeout := 2 * time.Minute
	if p.IncludeBody {
		timeout = 5 * time.Minute
	}
	err := msgOp(map[string]any{
		"op": "list", "account": p.AccountName, "mailbox": p.MailboxName,
		"limit": p.Limit, "offset": p.Offset, "unread": p.UnreadOnly, "flagged": p.FlaggedOnly,
		"since": isoOrEmpty(p.Since), "before": isoOrEmpty(p.Before), "withBody": p.IncludeBody,
	}, timeout, &raw)
	if err != nil {
		return nil, hangHint(err)
	}
	out := raw.MessageList
	out.Messages = make([]Message, 0, len(raw.Messages))
	for _, r := range raw.Messages {
		out.Messages = append(out.Messages, r.render(p.IncludeBody))
	}
	return &out, nil
}

type ShowParams struct {
	ID          string
	AccountName string // only for RFC Message-ID lookups
	MailboxName string // required for RFC Message-ID lookups
	NoBody      bool
	MailText    bool // use Mail's text instead of rendering the HTML part
}

func ShowMessage(p ShowParams) (*Message, error) {
	var raw rawMessage
	err := msgOp(map[string]any{
		"op": "show", "id": p.ID, "account": p.AccountName, "mailbox": p.MailboxName,
		"withBody": !p.NoBody, "mailText": p.MailText,
	}, 90*time.Second, &raw)
	if err != nil {
		return nil, hangHint(err)
	}
	m := raw.render(!p.NoBody)
	return &m, nil
}

// OpenMessage opens a message in Mail through a message: URL, an indexed
// lookup that doesn't scan mailboxes. A numeric id is first resolved to its
// RFC Message-ID.
func OpenMessage(id string) error {
	rfc := strings.Trim(strings.TrimSpace(id), "<>")
	if isNumeric(rfc) {
		var r struct {
			MessageID string `json:"messageId"`
		}
		if err := msgOp(map[string]any{"op": "openId", "id": rfc}, 30*time.Second, &r); err != nil {
			return err
		}
		rfc = strings.Trim(r.MessageID, "<>")
	}
	u := "message://" + url.PathEscape("<"+rfc+">")
	if out, err := exec.Command("open", u).CombinedOutput(); err != nil {
		return fmt.Errorf("open message: %s: %w", strings.TrimSpace(string(out)), err)
	}
	_, _ = exec.Command("osascript", "-e", `tell application "Mail" to activate`).Output()
	return nil
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// SearchParams bounds a search. See searchMessages in js/messages.js.
type SearchParams struct {
	AccountName string
	Mailboxes   []string // empty: every mailbox except Trash/Junk/Sent/Drafts/All Mail
	From        string
	Subject     string
	Query       string // subject, sender, then (with Body) message bodies
	Body        bool   // allow reading bodies for Query
	Since       time.Time
	Before      time.Time
	UnreadOnly  bool
	Limit       int  // results overall (and per mailbox); 0 = no limit
	IdsOnly     bool // rows from bulk columns only (id, sender, subject, date): fast for large selections
	NotFlagged  bool // skip flagged messages
	NotReplied  bool // skip messages you replied to
	MaxScan     int  // newest N messages per mailbox; 0 = all
	BodyLimit   int  // bodies read per mailbox
	Timeout     time.Duration
}

type SearchMailbox struct {
	Account          string `json:"account"`
	Mailbox          string `json:"mailbox"`
	Total            int    `json:"total"`
	Scanned          int    `json:"scanned"`
	Matched          int    `json:"matched"`
	Skipped          string `json:"skipped,omitempty"`
	Stopped          string `json:"stopped,omitempty"`
	Limited          bool   `json:"limited,omitempty"`
	BodyLimitReached bool   `json:"bodyLimitReached,omitempty"`
}

type SearchResult struct {
	Results          []Message       `json:"results"`
	Mailboxes        []SearchMailbox `json:"mailboxes,omitempty"`
	Truncated        bool            `json:"truncated"`
	TruncatedReasons []string        `json:"truncatedReasons"`
	Warnings         []string        `json:"warnings"`
}

func SearchMessages(p SearchParams, onProgress func(string)) (*SearchResult, error) {
	if p.From == "" && p.Subject == "" && p.Query == "" && p.Since.IsZero() && p.Before.IsZero() && !p.UnreadOnly {
		return nil, errors.New("give at least one of --from, --subject, --query, --since, --before or --unread")
	}
	if p.Timeout <= 0 {
		p.Timeout = 60 * time.Second
	}
	if p.Limit < 0 {
		p.Limit = 0
	}
	params := map[string]any{
		"idsOnly":    p.IdsOnly,
		"notFlagged": p.NotFlagged, "notReplied": p.NotReplied,
		"op": "search", "account": p.AccountName, "mailboxes": p.Mailboxes,
		"from": p.From, "subject": p.Subject, "query": p.Query, "body": p.Body,
		"since": isoOrEmpty(p.Since), "before": isoOrEmpty(p.Before), "unread": p.UnreadOnly,
		"limit": p.Limit, "maxScan": p.MaxScan, "bodyLimit": p.BodyLimit,
		"timeout": p.Timeout.Seconds(),
	}
	// The script stops itself at its budget. The kill deadline is a backstop
	// for one Apple event that never returns; rows streamed before it are kept.
	res, err := RunJXA(messagesJS, params, JXAOptions{Timeout: p.Timeout + 30*time.Second, OnProgress: onProgress})
	var out SearchResult
	switch {
	case err == nil:
		if err := json.Unmarshal(res.Data, &out); err != nil {
			return nil, fmt.Errorf("decode result: %w", err)
		}
	case errors.Is(err, ErrTimeout) && res != nil:
		out.Truncated = true
		out.TruncatedReasons = []string{"osascript was killed at the deadline; results are partial"}
		for _, row := range res.Rows {
			var m Message
			if json.Unmarshal(row, &m) == nil {
				out.Results = append(out.Results, m)
			}
		}
	default:
		return nil, hangHint(err)
	}
	sort.SliceStable(out.Results, func(i, j int) bool { return out.Results[i].DateReceived > out.Results[j].DateReceived })
	if p.Limit > 0 && len(out.Results) > p.Limit {
		out.Results = out.Results[:p.Limit]
		out.Truncated = true
		out.TruncatedReasons = append(out.TruncatedReasons, fmt.Sprintf("more than %d matches; showing the newest (--limit)", p.Limit))
	}
	if out.Results == nil {
		out.Results = []Message{}
	}
	if out.TruncatedReasons == nil {
		out.TruncatedReasons = []string{}
	}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	return &out, nil
}

// MutationResult is the per-message outcome of a batch change.
// Status is ok, missing, failed or skipped.
type MutationResult struct {
	ID      int64  `json:"id"`
	Status  string `json:"status"`
	Account string `json:"account,omitempty"`
	Mailbox string `json:"mailbox,omitempty"`
	Subject string `json:"subject,omitempty"`
	To      string `json:"to,omitempty"`
	Error   string `json:"error,omitempty"`
}

type MutationSummary struct {
	Action  string           `json:"action"`
	DryRun  bool             `json:"dryRun"`
	Results []MutationResult `json:"results"`
	OK      int              `json:"ok"`
	Missing int              `json:"missing"`
	Failed  int              `json:"failed"`
	Skipped int              `json:"skipped"`
}

// Err is non-nil when any message was missing or failed.
func (s *MutationSummary) Err() error {
	if s.Missing+s.Failed == 0 {
		return nil
	}
	var parts []string
	for _, r := range s.Results {
		if r.Status == "missing" || r.Status == "failed" {
			parts = append(parts, fmt.Sprintf("%d: %s", r.ID, r.Error))
		}
	}
	return fmt.Errorf("%d of %d messages failed (%s)", s.Missing+s.Failed, len(s.Results), strings.Join(parts, "; "))
}

type MutateParams struct {
	IDs           []string
	Action        string // read, unread, flag, unflag, move, archive, delete
	Target        string // move destination mailbox
	TargetAccount string // defaults to each message's own account
	Color         string // flag colour
	DryRun        bool
}

// mutationChunk is how many ids go to one osascript run. Smaller runs give
// progress and keep a stall from costing a whole large batch.
const mutationChunk = 500

// MutateMessages applies one action to many messages, mutationChunk ids per
// osascript run (~10 ms per message). Move, archive and delete give messages
// new ids. onProgress (optional) gets a line after each chunk.
func MutateMessages(p MutateParams, onProgress func(string)) (*MutationSummary, error) {
	if len(p.IDs) == 0 {
		return nil, errors.New("no message ids given")
	}
	for _, id := range p.IDs {
		if !isNumeric(id) {
			return nil, fmt.Errorf("%q is not a numeric amail id", id)
		}
	}
	if p.Color != "" && !contains(FlagColors, p.Color) {
		return nil, fmt.Errorf("unknown flag colour %q; valid: %s", p.Color, strings.Join(FlagColors, ", "))
	}
	if p.Action == "move" && p.Target == "" {
		return nil, errors.New("move needs a destination mailbox (--to)")
	}
	total := MutationSummary{Action: p.Action, DryRun: p.DryRun, Results: []MutationResult{}}
	for start := 0; start < len(p.IDs); start += mutationChunk {
		end := min(start+mutationChunk, len(p.IDs))
		chunk := p.IDs[start:end]
		var s MutationSummary
		timeout := 30*time.Second + time.Duration(len(chunk))*500*time.Millisecond
		err := msgOp(map[string]any{
			"op": "mutate", "ids": chunk, "action": p.Action, "target": p.Target,
			"targetAccount": p.TargetAccount, "color": p.Color, "dryRun": p.DryRun,
		}, timeout, &s)
		if err != nil {
			if start == 0 {
				return nil, hangHint(err)
			}
			// Report what was done; mark the rest as not attempted.
			for _, id := range p.IDs[start:] {
				n, _ := strconv.ParseInt(id, 10, 64)
				total.Results = append(total.Results, MutationResult{ID: n, Status: "failed", Error: "not attempted: " + hangHint(err).Error()})
				total.Failed++
			}
			return &total, nil
		}
		total.Results = append(total.Results, s.Results...)
		total.OK += s.OK
		total.Missing += s.Missing
		total.Failed += s.Failed
		total.Skipped += s.Skipped
		if onProgress != nil && len(p.IDs) > mutationChunk {
			onProgress(fmt.Sprintf("%d/%d done", end, len(p.IDs)))
		}
	}
	return &total, nil
}

type AttachmentList struct {
	ID          int64        `json:"id"`
	Subject     string       `json:"subject"`
	Attachments []Attachment `json:"attachments"`
}

func ListAttachments(id string) (*AttachmentList, error) {
	if !isNumeric(id) {
		return nil, fmt.Errorf("%q is not a numeric amail id", id)
	}
	var out AttachmentList
	if err := msgOp(map[string]any{"op": "attachments", "id": id}, 60*time.Second, &out); err != nil {
		return nil, hangHint(err)
	}
	return &out, nil
}

type AttachmentFile struct {
	Index int    `json:"index"`
	Name  string `json:"name,omitempty"`
	Path  string `json:"path"`
}

type SavedAttachments struct {
	ID    int64            `json:"id"`
	Saved []AttachmentFile `json:"saved"`
}

func SaveAttachments(id string, files []AttachmentFile) (*SavedAttachments, error) {
	var out SavedAttachments
	if err := msgOp(map[string]any{"op": "saveAttachments", "id": id, "files": files}, 2*time.Minute, &out); err != nil {
		return nil, hangHint(err)
	}
	return &out, nil
}

type MailboxMarkResult struct {
	Account string `json:"account"`
	Mailbox string `json:"mailbox"`
	Changed int    `json:"changed"`
	Error   string `json:"error,omitempty"`
}

type MarkReadResult struct {
	DryRun    bool                `json:"dryRun"`
	Read      bool                `json:"read"`
	Mailboxes []MailboxMarkResult `json:"mailboxes"`
}

// MarkMailboxesRead marks every message in a mailbox, and/or in each
// account's trash, junk or Archive mailbox, read (or unread).
func MarkMailboxesRead(account, mailbox string, kinds []string, unread, dryRun bool) (*MarkReadResult, error) {
	var out MarkReadResult
	err := msgOp(map[string]any{
		"op": "markRead", "account": account, "mailbox": mailbox, "kinds": kinds,
		"unread": unread, "dryRun": dryRun,
	}, 5*time.Minute, &out)
	if err != nil {
		return nil, hangHint(err)
	}
	return &out, nil
}

func Sync(account string) error {
	return msgOp(map[string]any{"op": "sync", "account": account}, 60*time.Second, nil)
}

type Health struct {
	Accounts int   `json:"accounts"`
	Ms       int64 `json:"ms"`
}

// CheckHealth asks Mail for its account count with a short timeout. A
// timeout usually means Mail's scripting interface is blocked (often by a
// body download stuck inside content()) and Mail needs restarting.
func CheckHealth(timeout time.Duration) (*Health, error) {
	var h Health
	if err := msgOp(map[string]any{"op": "health"}, timeout, &h); err != nil {
		return nil, err
	}
	return &h, nil
}

func hangHint(err error) error {
	if errors.Is(err, ErrTimeout) || strings.Contains(err.Error(), "-1712") {
		return fmt.Errorf("%w (Mail may be busy or hung; run `amail doctor`)", err)
	}
	return err
}
