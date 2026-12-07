package api

import (
	"encoding/json"
	"errors"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
)

var errPersonalSource = errors.New("selected source unavailable or changed")

func jsonPIM(value any) json.RawMessage { b, _ := json.Marshal(value); return b }

type personalMailTools struct {
	mail  *tmail.Manager
	infer personalInference
}

func (m personalMailTools) allowed(u auth.User) error {
	if m.mail == nil || !m.mail.Allowed(u.Name) || len(m.mail.Mailboxes(u.Name)) == 0 {
		return errors.New("mailbox access unavailable")
	}
	return nil
}

func limitPersonalText(s string, n int) string {
	chars := []rune(s)
	if len(chars) <= n {
		return s
	}
	return string(chars[:n-1]) + "…"
}
