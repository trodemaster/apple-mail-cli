package mail

import (
	"fmt"
	"time"
)

type Account struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	EmailAddresses []string `json:"emailAddresses"`
	FullName       string   `json:"fullName,omitempty"`
	Type           string   `json:"type"`
	Enabled        bool     `json:"enabled"`
}

func ListAccounts() ([]Account, error) {
	var accounts []Account
	if err := msgOp(map[string]any{"op": "accounts"}, 30*time.Second, &accounts); err != nil {
		return nil, fmt.Errorf("list accounts: %w", hangHint(err))
	}
	return accounts, nil
}
