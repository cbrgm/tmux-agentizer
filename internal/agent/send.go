package agent

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrBusy        = errors.New("busy: agent is working")
	ErrBlocked     = errors.New("blocked: agent waits for an answer")
	ErrUnconfirmed = errors.New("unconfirmed: text was typed but the agent did not start working")
	ErrNoState     = errors.New("agent reports no state, use --force to type anyway")
	ErrCopyMode    = errors.New("pane is in copy mode")
	ErrEmpty       = errors.New("nothing to send")
)

const (
	bufferPrefix   = "agentizer-"
	pasteSettle    = 150 * time.Millisecond
	confirmPoll    = 200 * time.Millisecond
	confirmTimeout = 5 * time.Second
)

func (s Store) Send(pane, text string, force bool) error {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return ErrEmpty
	}
	cur, err := s.pane(pane)
	if err != nil {
		return err
	}
	cur.State = s.effective(pane, cur.Name, cur.State)
	ready := cur.State == Idle || cur.State == Done || cur.State == Error
	if !force {
		switch {
		case cur.InMode:
			return ErrCopyMode
		case cur.State == Working:
			return ErrBusy
		case cur.State == Blocked:
			return ErrBlocked
		case !ready:
			return ErrNoState
		}
	}
	// One buffer per pane: two sends at the same time must not paste each
	// other's text.
	buffer := bufferPrefix + strings.TrimPrefix(pane, "%")
	if _, err := s.Tmux(text, "load-buffer", "-b", buffer, "-"); err != nil {
		return err
	}
	if _, err := s.Tmux.Run("paste-buffer", "-p", "-d", "-b", buffer, "-t", pane); err != nil {
		return err
	}
	time.Sleep(pasteSettle)
	if _, err := s.Tmux.Run("send-keys", "-t", pane, "Enter"); err != nil {
		return err
	}
	if !ready {
		return nil
	}
	for deadline := time.Now().Add(confirmTimeout); time.Until(deadline) > 0; time.Sleep(confirmPoll) {
		if cur, err := s.pane(pane); err == nil && cur.State == Working {
			return nil
		}
	}
	return ErrUnconfirmed
}
