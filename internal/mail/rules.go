package mail

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

//go:embed js/rules.js
var rulesJS string

//go:embed js/rules_eval.js
var rulesEvalJS string

//go:embed scripts/rules_apply_count.applescript
var rulesApplyCountScript string

//go:embed scripts/rules_apply_batch.applescript
var rulesApplyBatchScript string

// MaxConditionsPerRule is the convention for how many conditions a rule holds
// before a numbered sibling (name2, name3, ...) is used: Mail's rule editor
// becomes sluggish beyond about 80.
const MaxConditionsPerRule = 80

const ruleOpTimeout = 2 * time.Minute

// ruleTypeToAS maps short type names to Mail's RuleType enumerators.
var ruleTypeToAS = map[string]string{
	"from":          "from header",
	"to":            "to header",
	"cc":            "cc header",
	"to-or-cc":      "to or cc header",
	"subject":       "subject header",
	"any-recipient": "any recipient",
	"body":          "message content",
	"account":       "account",
	"header":        "header key",
	"every":         "matches every message",
	"junk":          "message is junk mail",
}

// qualifierToAS maps short qualifier names to Mail's RuleQualifier enumerators.
var qualifierToAS = map[string]string{
	"contains":     "does contain value",
	"not-contains": "does not contain value",
	"begins-with":  "begins with value",
	"ends-with":    "ends with value",
	"equals":       "equal to value",
}

// FlagColors are Mail's flag colours in flag-index order.
var FlagColors = []string{"red", "orange", "yellow", "green", "blue", "purple", "gray"}

// MessageColors are the values of Mail's HighlightColors enumeration that can be set.
var MessageColors = []string{"red", "orange", "yellow", "green", "blue", "purple", "gray", "none"}

func resolveEnum(kind, v string, m map[string]string) (string, error) {
	if as, ok := m[v]; ok {
		return as, nil
	}
	for _, as := range m {
		if as == v {
			return v, nil
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return "", fmt.Errorf("unknown %s %q; valid: %s", kind, v, strings.Join(keys, ", "))
}

// ShortRuleType returns the CLI name for one of Mail's RuleType values.
func ShortRuleType(as string) string { return shortName(as, ruleTypeToAS) }

// ShortQualifier returns the CLI name for one of Mail's RuleQualifier values.
func ShortQualifier(as string) string { return shortName(as, qualifierToAS) }

func shortName(as string, m map[string]string) string {
	for k, v := range m {
		if v == as {
			return k
		}
	}
	return as
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ConditionSpec describes one rule condition using CLI (short) or Mail names.
type ConditionSpec struct {
	Type       string
	Qualifier  string
	Expression string
	Header     string // only for type "header"
}

type conditionJS struct {
	RuleType   string `json:"ruleType"`
	Qualifier  string `json:"qualifier"`
	Expression string `json:"expression"`
	Header     string `json:"header,omitempty"`
}

func (c ConditionSpec) resolve() (conditionJS, error) {
	rt, err := resolveEnum("condition type", c.Type, ruleTypeToAS)
	if err != nil {
		return conditionJS{}, err
	}
	out := conditionJS{RuleType: rt, Expression: c.Expression, Header: c.Header}
	switch rt {
	case "matches every message", "message is junk mail":
		out.Qualifier = "none"
		out.Expression = ""
		return out, nil
	case "header key":
		if c.Header == "" {
			return out, errors.New("condition type header needs --header NAME")
		}
	}
	if c.Expression == "" {
		return out, errors.New("condition needs an --expression")
	}
	q, err := resolveEnum("qualifier", c.Qualifier, qualifierToAS)
	if err != nil {
		return out, err
	}
	out.Qualifier = q
	return out, nil
}

// ActionChanges lists rule actions to set. Nil fields are left unchanged.
// Move/Copy set to "" remove that action. Flag "none" removes the flag.
// Forward, redirect, reply and run-script are intentionally absent: amail
// never configures Mail to send mail.
type ActionChanges struct {
	Move        *string `json:"move,omitempty"`
	MoveAccount string  `json:"moveAccount,omitempty"`
	Copy        *string `json:"copy,omitempty"`
	CopyAccount string  `json:"copyAccount,omitempty"`
	MarkRead    *bool   `json:"markRead,omitempty"`
	Flag        *string `json:"flag,omitempty"`
	Delete      *bool   `json:"delete,omitempty"`
	Color       *string `json:"color,omitempty"`
	ColorText   *bool   `json:"colorText,omitempty"`
	Stop        *bool   `json:"stop,omitempty"`
}

// Empty reports whether no change is requested.
func (a ActionChanges) Empty() bool {
	return a.Move == nil && a.Copy == nil && a.MarkRead == nil && a.Flag == nil &&
		a.Delete == nil && a.Color == nil && a.ColorText == nil && a.Stop == nil
}

// Validate checks values and contradictory combinations.
func (a ActionChanges) Validate() error {
	if a.Flag != nil && *a.Flag != "none" && !contains(FlagColors, *a.Flag) {
		return fmt.Errorf("unknown flag colour %q; valid: %s, none", *a.Flag, strings.Join(FlagColors, ", "))
	}
	if a.Color != nil && !contains(MessageColors, *a.Color) {
		return fmt.Errorf("unknown message colour %q; valid: %s", *a.Color, strings.Join(MessageColors, ", "))
	}
	if a.Delete != nil && *a.Delete && a.Move != nil && *a.Move != "" {
		return errors.New("--delete and --move conflict: a deleted message goes to Trash")
	}
	return nil
}

// PerformsSomething reports whether the changes leave at least one action on
// a newly created rule (stop-evaluating alone does nothing to a message).
func (a ActionChanges) PerformsSomething() bool {
	return (a.Move != nil && *a.Move != "") || (a.Copy != nil && *a.Copy != "") ||
		(a.MarkRead != nil && *a.MarkRead) || (a.Flag != nil && *a.Flag != "none") ||
		(a.Delete != nil && *a.Delete) || (a.Color != nil && *a.Color != "none")
}

type RuleCondition struct {
	Index      int    `json:"index"`
	RuleType   string `json:"ruleType"`
	Qualifier  string `json:"qualifier"`
	Expression string `json:"expression"`
	Header     string `json:"header,omitempty"`
}

type RuleActions struct {
	MoveToMailbox string `json:"moveToMailbox,omitempty"`
	MoveToAccount string `json:"moveToAccount,omitempty"`
	CopyToMailbox string `json:"copyToMailbox,omitempty"`
	CopyToAccount string `json:"copyToAccount,omitempty"`
	DeleteMessage bool   `json:"deleteMessage"`
	MarkRead      bool   `json:"markRead"`
	MarkFlagged   bool   `json:"markFlagged"`
	FlagColor     string `json:"flagColor,omitempty"`
	Color         string `json:"color,omitempty"`
	ColorText     bool   `json:"colorText,omitempty"`
	ForwardTo     string `json:"forwardTo,omitempty"`
	RedirectTo    string `json:"redirectTo,omitempty"`
	ReplyText     string `json:"replyText,omitempty"`
	PlaySound     string `json:"playSound,omitempty"`
	RunScript     string `json:"runScript,omitempty"`
}

type Rule struct {
	Position               int             `json:"position"`
	Name                   string          `json:"name"`
	Enabled                bool            `json:"enabled"`
	AllConditionsMustBeMet bool            `json:"allConditionsMustBeMet"`
	StopEvaluatingRules    bool            `json:"stopEvaluatingRules"`
	Conditions             []RuleCondition `json:"conditions"`
	Actions                RuleActions     `json:"actions"`
}

func ruleOp(params map[string]any, out any) error {
	return RunJXAInto(rulesJS, params, ruleOpTimeout, out)
}

func ListRules() ([]Rule, error) {
	var rules []Rule
	if err := ruleOp(map[string]any{"op": "list"}, &rules); err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	return rules, nil
}

func ShowRule(name string) (*Rule, error) {
	var r Rule
	if err := ruleOp(map[string]any{"op": "show", "name": name}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

type CreateRuleParams struct {
	Name       string
	Enabled    bool
	MatchAll   bool
	Conditions []ConditionSpec
	Actions    ActionChanges
}

func CreateRule(p CreateRuleParams) (*Rule, error) {
	if p.Name == "" {
		return nil, errors.New("rule name is required")
	}
	if len(p.Conditions) == 0 {
		return nil, errors.New("a rule needs at least one condition")
	}
	conds := make([]conditionJS, 0, len(p.Conditions))
	for _, c := range p.Conditions {
		cj, err := c.resolve()
		if err != nil {
			return nil, err
		}
		conds = append(conds, cj)
	}
	if err := p.Actions.Validate(); err != nil {
		return nil, err
	}
	if !p.Actions.PerformsSomething() {
		return nil, errors.New("a rule needs at least one action (--move, --copy, --mark-read, --flag, --delete or --color)")
	}
	var r Rule
	err := ruleOp(map[string]any{
		"op": "create", "name": p.Name, "enabled": p.Enabled, "all": p.MatchAll,
		"conditions": conds, "actions": p.Actions,
	}, &r)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func DeleteRule(name string) (*Rule, error) {
	var r Rule
	if err := ruleOp(map[string]any{"op": "delete", "name": name}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func SetRuleEnabled(name string, enabled bool) (*Rule, error) {
	var r Rule
	if err := ruleOp(map[string]any{"op": "setEnabled", "name": name, "enabled": enabled}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func RenameRule(name, newName string) (*Rule, error) {
	if newName == "" {
		return nil, errors.New("new name is empty")
	}
	var r Rule
	if err := ruleOp(map[string]any{"op": "rename", "name": name, "newName": newName}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func SetRuleMatch(name string, all bool) (*Rule, error) {
	var r Rule
	if err := ruleOp(map[string]any{"op": "setMatch", "name": name, "all": all}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func SetRuleActions(name string, a ActionChanges) (*Rule, error) {
	if a.Empty() {
		return nil, errors.New("no action changes given")
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	var r Rule
	if err := ruleOp(map[string]any{"op": "setActions", "name": name, "actions": a}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

type AddConditionParams struct {
	RuleName  string
	Condition ConditionSpec
	// Overflow lets the condition go to (or create) a numbered sibling rule
	// when RuleName already has Limit conditions.
	Overflow bool
	Limit    int
}

type AddConditionResult struct {
	Rule           string `json:"rule"`
	Added          bool   `json:"added"`
	AlreadyPresent bool   `json:"alreadyPresent"`
	CreatedRule    bool   `json:"createdRule"`
	ConditionCount int    `json:"conditionCount"`
}

func AddRuleCondition(p AddConditionParams) (*AddConditionResult, error) {
	cj, err := p.Condition.resolve()
	if err != nil {
		return nil, err
	}
	if p.Limit <= 0 {
		p.Limit = MaxConditionsPerRule
	}
	var res AddConditionResult
	err = ruleOp(map[string]any{
		"op": "addCondition", "name": p.RuleName, "condition": cj,
		"overflow": p.Overflow, "limit": p.Limit,
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

type RemoveConditionParams struct {
	RuleName string
	// Index is the 1-based condition number from `rules show`. When Match has
	// an expression too, the condition at Index must equal it.
	Index int
	Match *ConditionSpec
}

type RemoveConditionResult struct {
	Rule           string        `json:"rule"`
	Removed        RuleCondition `json:"removed"`
	ConditionCount int           `json:"conditionCount"`
	// The rule is rebuilt to remove a condition (deleting one through
	// scripting crashes Mail), so it moves to the end of the rule list.
	OldPosition int `json:"oldPosition"`
	NewPosition int `json:"newPosition"`
}

func RemoveRuleCondition(p RemoveConditionParams) (*RemoveConditionResult, error) {
	params := map[string]any{"op": "removeCondition", "name": p.RuleName, "index": p.Index}
	if p.Match != nil {
		cj, err := p.Match.resolve()
		if err != nil {
			return nil, err
		}
		params["match"] = cj
	}
	if p.Index <= 0 && p.Match == nil {
		return nil, errors.New("give --index N or --type/--qualifier/--expression")
	}
	var res RemoveConditionResult
	if err := ruleOp(params, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// EvaluateParams controls rule evaluation against a mailbox.
type EvaluateParams struct {
	RuleName       string        `json:"rule,omitempty"` // empty: every enabled rule (dry run only)
	AccountName    string        `json:"account,omitempty"`
	MailboxName    string        `json:"mailbox"`
	DryRun         bool          `json:"dryRun"`
	MaxScan        int           `json:"maxScan"`        // newest N messages; 0 = all
	RecipientLimit int           `json:"recipientLimit"` // per-message recipient lookups
	ShowLimit      int           `json:"showLimit"`      // matches described per rule
	Timeout        time.Duration `json:"-"`
	TimeoutSeconds float64       `json:"timeout"`
}

type MatchedMessage struct {
	ID           int64  `json:"id"`
	Sender       string `json:"sender,omitempty"`
	Subject      string `json:"subject,omitempty"`
	DateReceived string `json:"dateReceived,omitempty"`
}

type RuleMatchResult struct {
	Rule         string           `json:"rule"`
	Position     int              `json:"position"`
	Enabled      bool             `json:"enabled"`
	MatchAll     bool             `json:"matchAll"`
	Matched      int              `json:"matched"`
	Undetermined int              `json:"undetermined"`
	Matches      []MatchedMessage `json:"matches"`
	MatchedIDs   []int64          `json:"matchedIds"`
}

type AppliedMessage struct {
	ID     int64  `json:"id"`
	Status string `json:"status"` // ok, failed, skipped
	Error  string `json:"error,omitempty"`
}

type EvaluateResult struct {
	Account         string            `json:"account"`
	Mailbox         string            `json:"mailbox"`
	Total           int               `json:"total"`
	Scanned         int               `json:"scanned"`
	Truncated       bool              `json:"truncated"`
	TruncatedReason string            `json:"truncatedReason,omitempty"`
	DryRun          bool              `json:"dryRun"`
	Rules           []RuleMatchResult `json:"rules"`
	Warnings        []string          `json:"warnings"`
	Applied         []AppliedMessage  `json:"applied,omitempty"`
	Counts          *struct {
		OK      int `json:"ok"`
		Failed  int `json:"failed"`
		Skipped int `json:"skipped"`
	} `json:"counts,omitempty"`
	SkippedActions []string `json:"skippedActions,omitempty"`
}

// EvaluateRules evaluates one rule (or every enabled rule, dry run only)
// against a mailbox and, unless DryRun, performs that rule's actions on the
// matches. Moved messages get new ids in their destination mailbox.
func EvaluateRules(p EvaluateParams, onProgress func(string)) (*EvaluateResult, error) {
	if p.MailboxName == "" {
		p.MailboxName = "INBOX"
	}
	if !p.DryRun && p.RuleName == "" {
		return nil, errors.New("applying actions needs --rule")
	}
	if p.Timeout <= 0 {
		p.Timeout = 2 * time.Minute
	}
	if p.ShowLimit == 0 {
		p.ShowLimit = 50
	}
	p.TimeoutSeconds = p.Timeout.Seconds()
	// The script stops itself at the budget; the kill deadline is a backstop
	// for a single Apple event that never returns.
	res, err := RunJXA(rulesEvalJS, p, JXAOptions{Timeout: p.Timeout + 60*time.Second, OnProgress: onProgress})
	if err != nil {
		return nil, err
	}
	var out EvaluateResult
	if err := json.Unmarshal(res.Data, &out); err != nil {
		return nil, fmt.Errorf("decode result: %w", err)
	}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	return &out, nil
}

// ApplyRulesParams drives the legacy "all rules" apply, which asks Mail itself
// to run every enabled rule (perform mail action with messages) in batches.
type ApplyRulesParams struct {
	MailboxName string // default: "INBOX"
	AccountName string // optional; empty = all accounts
	BatchSize   int    // default: 500
}

type ApplyRulesResult struct {
	Account       string `json:"account"`
	Mailbox       string `json:"mailbox"`
	OriginalCount int    `json:"originalCount"`
	MovedCount    int    `json:"movedCount"`
	FinalCount    int    `json:"finalCount"`
}

type applyBatchParams struct {
	AccountName string
	MailboxName string
	Start       int // 1-based index of the batch's first message
	BatchSize   int
}

type applyCountParams struct {
	AccountName string
	MailboxName string
}

// ApplyRules applies all enabled Mail.app rules to a mailbox by running
// batched osascript calls from Go, avoiding the 5-minute timeout.
// The progress callback (if non-nil) is called after each batch with
// (accountName, batchNum, totalBatches, movedSoFar).
func ApplyRules(p ApplyRulesParams, progress func(account string, batch, total, moved int)) ([]ApplyRulesResult, error) {
	if p.MailboxName == "" {
		p.MailboxName = "INBOX"
	}
	if p.BatchSize <= 0 {
		p.BatchSize = 500
	}

	accounts, err := ListAccounts()
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}

	var results []ApplyRulesResult
	for _, acc := range accounts {
		if p.AccountName != "" && acc.Name != p.AccountName {
			continue
		}
		countOut, err := RenderScript(rulesApplyCountScript, applyCountParams{
			AccountName: acc.Name,
			MailboxName: p.MailboxName,
		})
		if err != nil {
			continue // account doesn't have this mailbox
		}
		originalCount := 0
		fmt.Sscanf(strings.TrimSpace(countOut), "%d", &originalCount)
		if originalCount == 0 {
			continue
		}

		totalBatches := (originalCount + p.BatchSize - 1) / p.BatchSize
		totalMoved := 0
		// Messages a batch moves out shift later ones down, so the next
		// batch starts BatchSize-moved further on.
		start := 1
		for batch := 1; batch <= totalBatches; batch++ {
			if progress != nil {
				progress(acc.Name, batch, totalBatches, totalMoved)
			}
			out, err := RenderScriptResilient(rulesApplyBatchScript, applyBatchParams{
				AccountName: acc.Name,
				MailboxName: p.MailboxName,
				Start:       start,
				BatchSize:   p.BatchSize,
			}, nil)
			if err != nil {
				return nil, fmt.Errorf("apply batch %d/%d for %s: %w", batch, totalBatches, acc.Name, err)
			}
			moved := 0
			fmt.Sscanf(strings.TrimSpace(out), "%d", &moved)
			totalMoved += moved
			start += p.BatchSize - moved
		}

		finalOut, _ := RenderScript(rulesApplyCountScript, applyCountParams{
			AccountName: acc.Name,
			MailboxName: p.MailboxName,
		})
		finalCount := 0
		fmt.Sscanf(strings.TrimSpace(finalOut), "%d", &finalCount)

		results = append(results, ApplyRulesResult{
			Account:       acc.Name,
			Mailbox:       p.MailboxName,
			OriginalCount: originalCount,
			MovedCount:    totalMoved,
			FinalCount:    finalCount,
		})
	}
	return results, nil
}
