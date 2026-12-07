package mail

import (
	"fmt"
	"time"
)

type Mailbox struct {
	Name        string `json:"name"`
	Account     string `json:"account"`
	UnreadCount int    `json:"unreadCount"`
	TotalCount  *int   `json:"totalCount,omitempty"`
}

// ListMailboxes lists mailboxes with unread counts (one bulk read per
// account). withCounts adds total counts, which costs one call per mailbox.
func ListMailboxes(accountName string, withCounts bool) ([]Mailbox, error) {
	var out []Mailbox
	if err := msgOp(map[string]any{"op": "mailboxes", "account": accountName, "counts": withCounts}, 2*time.Minute, &out); err != nil {
		return nil, fmt.Errorf("list mailboxes: %w", hangHint(err))
	}
	return out, nil
}
