package mail

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed scripts/send.applescript
var sendScript string

//go:embed scripts/draft.applescript
var draftScript string

type SendParams struct {
	From        string // optional sender address; Mail's default when empty
	To          []string
	CC          []string
	BCC         []string
	Subject     string
	Body        string
	Attachments []string
}

func (p *SendParams) validate(needTo bool) error {
	if needTo && len(p.To) == 0 {
		return errors.New("--to is required")
	}
	for i, a := range p.Attachments {
		abs, err := filepath.Abs(a)
		if err != nil {
			return err
		}
		if _, err := os.Stat(abs); err != nil {
			return fmt.Errorf("attachment %s: %w", a, err)
		}
		p.Attachments[i] = abs
	}
	return nil
}

// Send composes and sends a message immediately.
func Send(p SendParams) error {
	if err := p.validate(true); err != nil {
		return err
	}
	if _, err := RenderScript(sendScript, p); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	return nil
}

// Draft opens a visible compose window in Mail with the message filled in.
// Nothing is sent; the user reviews it and presses Send (or closes it, and
// Mail offers to keep it in Drafts).
func Draft(p SendParams) error {
	if err := p.validate(false); err != nil {
		return err
	}
	if _, err := RenderScript(draftScript, p); err != nil {
		return fmt.Errorf("draft: %w", err)
	}
	return nil
}
