package kyce

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Per-account store. The only payload this protocol can deliver is a user-edited draft.
type PhoneDraft struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Text     string `json:"text"`
	Revision int    `json:"revision"`
	Opened   bool   `json:"opened"`
}
type Phone struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Paired bool         `json:"paired"`
	Seen   int64        `json:"seen"`
	Drafts []PhoneDraft `json:"drafts"`
}
type phoneEntry struct {
	Phone
	Hash  string
	Until int64
}
type phoneFile struct{ Devices []phoneEntry }
type PhoneCommand struct {
	RequestID string `json:"requestId"`
	Op        string `json:"op"`
	Device    string `json:"device"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Number    string `json:"number"`
	Text      string `json:"text"`
	Revision  int    `json:"revision"`
	Secret    string `json:"secret"`
}
type PhoneReply struct {
	Devices []Phone `json:"devices,omitempty"`
	Device  *Phone  `json:"device,omitempty"`
	Code    string  `json:"code,omitempty"`
}

var ErrPhoneAuth = errors.New("Gerätekopplung ungültig oder abgelaufen")
var ErrPhoneConflict = errors.New("Auftrag inzwischen geändert oder nicht verfügbar")
var internationalNumber = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

func phoneRandom(n int) string  { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func phoneHash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func validPhoneKey(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}

func (s *Store) PhoneRequest(c PhoneCommand, deviceKey string, local bool) (PhoneReply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var reply PhoneReply
	err := s.with(local && c.Op == "pair", func(root *os.Root) error {
		var f phoneFile
		err := readJSON(root, "phones.json", &f, 16<<20)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		now := time.Now().Unix()
		if local && c.Op == "list" {
			for _, p := range f.Devices {
				if p.Paired || now < p.Until {
					reply.Devices = append(reply.Devices, p.Phone)
				}
			}
			return nil
		}
		if local && c.Op == "pair" {
			name := strings.TrimSpace(c.Name)
			if name == "" || len(name) > 80 {
				return errors.New("Gerätename erforderlich (maximal 80 Bytes)")
			}
			kept := f.Devices[:0]
			for _, p := range f.Devices {
				if p.Paired || now < p.Until {
					kept = append(kept, p)
				}
			}
			f.Devices = kept
			if len(kept) >= 12 {
				return errors.New("Geräteliste voll")
			}
			code := phoneRandom(32)
			p := Phone{ID: phoneRandom(16), Name: name}
			f.Devices = append(f.Devices, phoneEntry{Phone: p, Hash: phoneHash(code), Until: now + 600})
			reply.Code = code
			reply.Device = &p
		} else {
			i := -1
			for k := range f.Devices {
				if f.Devices[k].ID == c.Device {
					i = k
					break
				}
			}
			if i < 0 {
				return ErrPhoneAuth
			}
			p := &f.Devices[i]
			if !local {
				if !validPhoneKey(deviceKey) || subtle.ConstantTimeCompare([]byte(phoneHash(deviceKey)), []byte(p.Hash)) != 1 {
					return ErrPhoneAuth
				}
				if c.Op == "claim" {
					if p.Paired || now >= p.Until || !validPhoneKey(c.Secret) || c.Secret == deviceKey {
						return ErrPhoneAuth
					}
					p.Hash = phoneHash(c.Secret)
					p.Paired = true
					p.Until = 0
				} else if !p.Paired || (c.Op != "poll" && c.Op != "open") {
					return ErrPhoneAuth
				}
				if c.Op == "poll" && now-p.Seen < 30 {
					reply.Device = &p.Phone
					return nil
				}
				p.Seen = now
			}
			switch c.Op {
			case "claim", "poll":
				if local {
					return ErrPhoneAuth
				}
			case "revoke":
				if !local {
					return ErrPhoneAuth
				}
				f.Devices = append(f.Devices[:i], f.Devices[i+1:]...)
			case "save", "remove", "open":
				if !p.Paired || (c.Op == "open") == local {
					return ErrPhoneAuth
				}
				if err := applyPhoneDraft(p, c); err != nil {
					return err
				}
			default:
				return errors.New("Unbekannte Aktion")
			}
			if c.Op != "revoke" {
				reply.Device = &p.Phone
			}
		}
		return volumedata.WriteJSON(root, "phones.json", f)
	})
	return reply, err
}

// RevokePhones unpairs every phone of the account; their drafts go along.
func (s *Store) RevokePhones() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.with(false, func(root *os.Root) error {
		if root == nil {
			return nil
		}
		if _, err := root.Lstat("phones.json"); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return volumedata.WriteJSON(root, "phones.json", phoneFile{})
	})
}

func applyPhoneDraft(p *phoneEntry, c PhoneCommand) error {
	k := -1
	for j := range p.Drafts {
		if p.Drafts[j].ID == c.ID {
			k = j
			break
		}
	}
	if c.Op == "save" {
		if !internationalNumber.MatchString(c.Number) || strings.TrimSpace(c.Text) == "" || utf8.RuneCountInString(c.Text) > 4096 {
			return errors.New("Internationale Rufnummer und Entwurf mit bis zu 4096 Zeichen erforderlich")
		}
		if c.ID == "" && c.Revision == 0 {
			id := c.RequestID
			if id == "" {
				id = phoneRandom(16)
			} else {
				if len(id) != 32 {
					return errors.New("Ungültige Auftragskennung")
				}
				if _, err := hex.DecodeString(id); err != nil {
					return errors.New("Ungültige Auftragskennung")
				}
				for _, existing := range p.Drafts {
					if existing.ID == id {
						if existing.Revision == 1 && existing.Number == c.Number && existing.Text == c.Text {
							return nil
						}
						return ErrPhoneConflict
					}
				}
			}
			if len(p.Drafts) >= 32 {
				return errors.New("Auftragsliste voll")
			}
			p.Drafts = append(p.Drafts, PhoneDraft{ID: id, Number: c.Number, Text: c.Text, Revision: 1})
		} else if k >= 0 && !p.Drafts[k].Opened && p.Drafts[k].Revision == c.Revision {
			p.Drafts[k].Number = c.Number
			p.Drafts[k].Text = c.Text
			p.Drafts[k].Revision++
		} else {
			return ErrPhoneConflict
		}
	} else {
		if k < 0 || p.Drafts[k].Revision != c.Revision {
			return ErrPhoneConflict
		}
		if c.Op == "remove" {
			p.Drafts = append(p.Drafts[:k], p.Drafts[k+1:]...)
		} else {
			p.Drafts[k].Opened = true
		}
	}
	return nil
}
