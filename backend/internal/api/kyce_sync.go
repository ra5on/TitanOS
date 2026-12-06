package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

type kyceMirror struct {
	Chats     bool            `json:"chats"`
	Grant     string          `json:"grant"`
	State     json.RawMessage `json:"state"`
	Caps      json.RawMessage `json:"caps"`
	Knowledge []string        `json:"knowledge"`
	Pending   []kyceCall      `json:"pending"`
	Receipts  []kyceReply     `json:"receipts"`
	Updated   time.Time       `json:"updated"`
}
type kyceChange struct {
	Hold      bool            `json:"hold"`
	Chats     bool            `json:"chats"`
	Expires   int64           `json:"expires"`
	Grant     string          `json:"grant"`
	State     json.RawMessage `json:"state"`
	Caps      json.RawMessage `json:"caps"`
	Knowledge []string        `json:"knowledge"`
	Ack       *kyceReply      `json:"ack"`
	Method    string          `json:"method"`
	Args      json.RawMessage `json:"args"`
	ID        string          `json:"id"`
	// 1.89: TitanOS opened Kyce (or came back to it): wake the phone so it
	// sends what changed there, without writing anything.
	Refresh bool `json:"refresh"`
}

// Persist only opted-in data on the account volume. A new grant invalidates
// old commands. A durable command is redelivered by ID until acknowledged;
// Android journals the ID before acting and won't repeat uncertain effects.
func (m *kyceMirror) change(in kyceChange, phone, paused bool, now time.Time) error {
	if phone {
		if len(in.Grant) != 36 {
			return errPersonalDenied
		}
		if in.Grant != m.Grant {
			if len(in.State) == 0 {
				return errPersonalMissing
			}
			*m = kyceMirror{Grant: in.Grant}
		}
		if len(in.State) > 0 {
			if len(in.Knowledge) > 5000 {
				return errPersonalDenied
			}
			m.Chats = in.Chats
			m.State, m.Caps, m.Knowledge, m.Updated = in.State, in.Caps, in.Knowledge, now
		}
		if in.Ack != nil && len(m.Pending) > 0 && m.Pending[0].ID == in.Ack.ID {
			if len(in.Ack.Value) > 2048 || len(in.Ack.Error) > 2048 {
				return errPersonalDenied
			}
			cmd := m.Pending[0]
			in.Ack.Command = &cmd
			m.Pending = m.Pending[1:]
			m.Receipts = append(m.Receipts, *in.Ack)
			if len(m.Receipts) > 24 {
				m.Receipts = m.Receipts[1:]
			}
		}
		return nil
	}
	switch in.Method {
	case "":
		return nil
	case "release":
		for i, c := range m.Pending {
			if c.ID == in.ID && c.Hold && !paused {
				m.Pending[i].Hold = false
				return nil
			}
		}
		return errPersonalDenied
	case "withdraw":
		// If already handed over, a withdrawal could falsely promise cancellation.
		for i, c := range m.Pending {
			if c.ID == in.ID && !c.Claimed {
				m.Pending = slices.Delete(m.Pending, i, i+1)
				return nil
			}
		}
		return errPersonalDenied
	case "prefs", "submit", "approve":
		if in.Expires != 0 && in.Expires <= now.UnixMilli() {
			return errPersonalDenied
		}
		if in.ID == "" {
			in.ID = rand.Text()
		}
		if !personalIDPattern.MatchString(in.ID) || len(in.ID) > 80 || strings.ContainsAny(in.ID, ".:") {
			return errPersonalDenied
		}
		for _, p := range m.Pending {
			if p.ID == in.ID {
				return nil
			}
		}
		for _, p := range m.Receipts {
			if p.ID == in.ID {
				return nil
			}
		}
		if paused || in.Grant == "" || in.Grant != m.Grant || len(m.Pending) >= 12 || len(in.Args) == 0 || in.Args[0] != '{' || len(in.Args) > 128<<10 {
			return errPersonalDenied
		}
		for _, p := range m.Pending {
			if in.Method == "prefs" && p.Method == "prefs" || p.Method == in.Method && string(p.Args) == string(in.Args) {
				return errPersonalDenied
			}
		}
		m.Pending = append(m.Pending, kyceCall{Hold: in.Hold, Created: now.UnixMilli(), ID: in.ID, Expires: in.Expires, Method: in.Method, Args: in.Args, Granted: m.Grant})
		return nil
	}
	return errPersonalDenied
}

func (s *Server) kyceSync(w http.ResponseWriter, r *http.Request, id string, phone bool) bool {
	u := currentUser(r)
	var in kyceChange
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if !readJSONBody(w, r, &in) {
		return false
	}
	var result any
	write := len(in.State) > 0 || in.Ack != nil || in.Method != ""
	// A polling phone only writes when it actually claims new work.
	needsClaim := false
	txn := func(a *personalAccount) error {
		if a.Kyce == nil {
			a.Kyce = map[string]*kyceMirror{}
		}
		m := a.Kyce[id]
		if m == nil {
			if !phone || len(in.State) == 0 {
				return errPersonalMissing
			}
			for key := range a.Kyce {
				if _, err := s.appDevices.Device(u, key); err != nil {
					delete(a.Kyce, key)
				}
			}
			if len(a.Kyce) >= 6 {
				return errPersonalDenied
			}
			m = &kyceMirror{}
			a.Kyce[id] = m
		}
		paused := a.Settings.Paused || a.Settings.Kill != nil
		if err := m.change(in, phone, paused, time.Now()); err != nil {
			return err
		}
		if !phone {
			result = m
			return nil
		}
		var next *kyceCall
		if !paused && len(m.Pending) > 0 && !m.Pending[0].Hold {
			next = &m.Pending[0]
			if !next.Claimed {
				if !write {
					needsClaim = true
					return nil
				}
				next.Claimed = true
			}
		}
		// 1.88: one knowledge for TitanOS and every paired phone. The phone
		// gets what TitanOS and the other phones know, never its own back.
		var knowledge []string
		for _, e := range s.kyceMemoryExcept(u, a, id) {
			knowledge = append(knowledge, e.Text)
		}
		result = map[string]any{"next": next, "knowledge": knowledge, "paused": paused}
		return nil
	}
	err := s.personalTxn(u, write, txn)
	if err == nil && needsClaim {
		write = true
		err = s.personalTxn(u, true, txn)
	}
	personalRespond(w, result, err)
	return !phone && (write || in.Refresh) && err == nil
}

// Mirror entries never replace a native memory and are never sent back
// as native entries. A revoked device cannot contribute to new answers.
func (s *Server) kyceMemory(u auth.User, a *personalAccount) []pa.MemoryEntry {
	return s.kyceMemoryExcept(u, a, "")
}
func (s *Server) kyceMemoryExcept(u auth.User, a *personalAccount, skip string) []pa.MemoryEntry {
	list := personalMemoryEntries(a)
	if s.appDevices == nil || len(a.Kyce) == 0 {
		return list
	}
	list = slices.Clone(list)
	for id, m := range a.Kyce {
		if id == skip {
			continue
		}
		if _, err := s.appDevices.Device(u, id); err != nil {
			continue
		}
		for _, text := range m.Knowledge {
			if strings.TrimSpace(text) == "" || len(text) > 8000 {
				continue
			}
			list = append(list, pa.MemoryEntry{Text: "[Kyce Android] " + text, From: "agent", Source: "foreign", Updated: m.Updated})
		}
	}
	return list
}
