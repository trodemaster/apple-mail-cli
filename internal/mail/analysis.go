package mail

import (
	_ "embed"
	"time"
)

//go:embed js/analysis.js
var analysisJS string

type SenderRuleRef struct {
	Rule      string `json:"rule"`
	Enabled   bool   `json:"enabled"`
	MoveTo    string `json:"moveTo,omitempty"`
	Condition int    `json:"condition"`
}

type SenderGroup struct {
	Key       string          `json:"key"`
	Count     int             `json:"count"`
	Unread    int             `json:"unread"`
	Flagged   int             `json:"flagged"`
	Replied   int             `json:"replied"` // messages you replied to: a strong keep signal
	FirstDate string          `json:"firstDate"`
	LastDate  string          `json:"lastDate"`
	Names     []string        `json:"names"`
	Mailboxes map[string]int  `json:"mailboxes"`
	Rules     []SenderRuleRef `json:"rules"`
}

type StatsMailbox struct {
	Account string `json:"account"`
	Mailbox string `json:"mailbox"`
	Total   int    `json:"total"`
	Counted int    `json:"counted"`
	Skipped string `json:"skipped,omitempty"`
}

type SenderStats struct {
	By          string         `json:"by"`
	Groups      []SenderGroup  `json:"groups"`
	TotalGroups int            `json:"totalGroups"`
	Mailboxes   []StatsMailbox `json:"mailboxes"`
	Truncated   bool           `json:"truncated"`
}

type SenderStatsParams struct {
	AccountName string
	Mailboxes   []string // empty: all but Trash/Junk/Sent/Drafts/All Mail
	By          string   // domain, base, address
	Top         int      // 0 = all groups
	Sort        string   // count (default), unread, stale (oldest last message first)
	Since       time.Time
	Before      time.Time
	Timeout     time.Duration
}

// SenderStatistics groups messages by sender domain, base domain or address,
// with counts, unread/flagged counts, date range, the mailboxes they sit in
// and the rules whose from-conditions match the group's latest sender.
func SenderStatistics(p SenderStatsParams, onProgress func(string)) (*SenderStats, error) {
	if p.Timeout <= 0 {
		p.Timeout = 2 * time.Minute
	}
	var out SenderStats
	err := runAnalysis(map[string]any{
		"op": "senders", "account": p.AccountName, "mailboxes": p.Mailboxes, "by": p.By, "top": p.Top, "sort": p.Sort,
		"since": isoOrEmpty(p.Since), "before": isoOrEmpty(p.Before), "timeout": p.Timeout.Seconds(),
	}, p.Timeout, onProgress, &out)
	if err != nil {
		return nil, err
	}
	if out.Groups == nil {
		out.Groups = []SenderGroup{}
	}
	return &out, nil
}

type AuditFinding struct {
	Severity  string `json:"severity"` // error, warning, info
	Rule      string `json:"rule"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	Condition int    `json:"condition,omitempty"`
}

type AuditCondition struct {
	Index         int    `json:"index"`
	RuleType      string `json:"ruleType"`
	Qualifier     string `json:"qualifier"`
	Expression    string `json:"expression"`
	InSource      *int   `json:"inSource,omitempty"`
	InDestination *int   `json:"inDestination,omitempty"`
	LastSeen      string `json:"lastSeen,omitempty"`
	Unevaluated   bool   `json:"unevaluated,omitempty"`
}

type AuditRule struct {
	Name           string           `json:"name"`
	Position       int              `json:"position"`
	Enabled        bool             `json:"enabled"`
	MatchAll       bool             `json:"matchAll"`
	MoveTo         string           `json:"moveTo"`
	ConditionCount int              `json:"conditionCount"`
	Conditions     []AuditCondition `json:"conditions,omitempty"`
}

type RulesAuditResult struct {
	Rules            []AuditRule    `json:"rules"`
	Findings         []AuditFinding `json:"findings"`
	Counts           map[string]int `json:"counts"`
	Source           string         `json:"source"`
	Truncated        bool           `json:"truncated"`
	SkippedMailboxes []struct {
		Mailbox string `json:"mailbox"`
		Reason  string `json:"reason"`
	} `json:"skippedMailboxes"`
}

type RulesAuditParams struct {
	AccountName   string
	Source        string // mailbox rules file from; default INBOX
	Usage         bool   // count matches per condition in source and destination
	MaxConditions int
	Timeout       time.Duration
}

// AuditRules checks rules for duplicates, conflicts, overlaps, broad or
// malformed conditions and, with Usage, how many messages each from/subject
// condition matches in the source mailbox and in the rule's destination.
// It never changes anything.
func AuditRules(p RulesAuditParams, onProgress func(string)) (*RulesAuditResult, error) {
	if p.Timeout <= 0 {
		p.Timeout = 3 * time.Minute
	}
	var out RulesAuditResult
	err := runAnalysis(map[string]any{
		"op": "audit", "account": p.AccountName, "source": p.Source, "usage": p.Usage,
		"maxConditions": p.MaxConditions, "timeout": p.Timeout.Seconds(),
	}, p.Timeout, onProgress, &out)
	if err != nil {
		return nil, err
	}
	if out.Findings == nil {
		out.Findings = []AuditFinding{}
	}
	return &out, nil
}

func runAnalysis(params map[string]any, budget time.Duration, onProgress func(string), out any) error {
	res, err := RunJXA(analysisJS, params, JXAOptions{Timeout: budget + 60*time.Second, OnProgress: onProgress})
	if err != nil {
		return hangHint(err)
	}
	return decodeInto(res.Data, out)
}
