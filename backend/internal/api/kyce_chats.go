package api

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Only completed conversation text crosses devices. No approval, model
// credentials, attachment binary, notification handle or executable job.
type kyceTurn struct {
	ID       string `json:"id"`
	Thread   string `json:"thread"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Time     int64  `json:"time"`
	Device   string `json:"device"`
	// 1.88: Title names the conversation (a contact for a messenger
	// conversation), Kind is "incoming" for a messenger conversation the
	// phone answered or suggested an answer in. Both optional for 0.20.
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind,omitempty"`
}
type kyceArchive struct {
	Grant string     `json:"grant"`
	Turns []kyceTurn `json:"turns"`
}

func kyceFile(u auth.User, id string) string {
	return "kyce-" + personalDigest([]string{personalKey(u), id}) + ".json"
}

// 1.88: since every conversation is shared (messenger conversations
// included), the archive is sealed on the data volume. Its key lives in
// /config, apart from the volume, and belongs to one account incarnation,
// so a copy of the volume alone discloses nothing.
func kyceSealedFile(u auth.User, id string) string {
	return "kyce-" + personalDigest([]string{personalKey(u), id}) + ".sealed"
}

const kyceArchiveMax = 48 << 20

func (s *Server) kyceCipher(u auth.User, create bool) (cipher.AEAD, error) {
	path := fmt.Sprintf("users/%s/kyce-archive-%d.key", u.Name, u.Created.UnixNano())
	key, err := s.opts.Store.Read(path)
	if errors.Is(err, fs.ErrNotExist) && create {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
		if err = s.opts.Store.Write(path, key); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("kyce archive key unavailable")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s *Server) kyceWriteArchive(root *os.Root, u auth.User, id string, archive kyceArchive) error {
	buf, err := json.Marshal(archive)
	if err != nil {
		return err
	}
	if len(buf) >= kyceArchiveMax {
		return errPersonalFull
	}
	c, err := s.kyceCipher(u, true)
	if err != nil {
		return err
	}
	name := kyceSealedFile(u, id)
	if err = volumedata.Write(root, name, c.Seal(nil, nil, buf, []byte(name))); err != nil {
		return err
	}
	// The readable copy of 1.87 goes once the sealed one is there.
	if err = root.Remove(kyceFile(u, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Server) kyceReadArchive(root *os.Root, u auth.User, id string) (kyceArchive, error) {
	var archive kyceArchive
	name := kyceSealedFile(u, id)
	st, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		// Written by 1.87, before the archive was sealed.
		err = volumedata.ReadJSON(root, kyceFile(u, id), &archive, 24<<20)
		return archive, err
	}
	if err != nil {
		return archive, err
	}
	if !st.Mode().IsRegular() || st.Size() > kyceArchiveMax+64 {
		return archive, errors.New("invalid kyce archive")
	}
	f, err := root.Open(name)
	if err != nil {
		return archive, err
	}
	defer f.Close()
	sealed, err := io.ReadAll(io.LimitReader(f, kyceArchiveMax+64))
	if err != nil {
		return archive, err
	}
	c, err := s.kyceCipher(u, false)
	if err != nil {
		return archive, err
	}
	plain, err := c.Open(nil, nil, sealed, []byte(name))
	if err != nil {
		return archive, err
	}
	err = json.Unmarshal(plain, &archive)
	return archive, err
}

func (s *Server) kyceTurns(root *os.Root, u auth.User, a *personalAccount, exclude string) ([]kyceTurn, error) {
	out := []kyceTurn{}
	for id, m := range a.Kyce {
		// 1.88: a paired phone always shares its conversations.
		if id == exclude || s.appDevices == nil {
			continue
		}
		if _, err := s.appDevices.Device(u, id); err != nil {
			continue
		}
		archive, err := s.kyceReadArchive(root, u, id)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if archive.Grant == m.Grant {
			out = append(out, archive.Turns...)
		}
	}
	slices.SortFunc(out, func(a, b kyceTurn) int {
		if a.Time < b.Time {
			return -1
		}
		if a.Time > b.Time {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *Server) kyceChats(w http.ResponseWriter, r *http.Request, id string, phone bool) {
	var in struct {
		Grant string     `json:"grant"`
		Turns []kyceTurn `json:"turns"`
		Known string     `json:"known"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 40<<20)
	if !readJSONBody(w, r, &in) {
		return
	}
	u := currentUser(r)
	var snapshot *personalAccount
	var out []kyceTurn
	err := s.personalTxnRoot(u, false, func(root *os.Root, a *personalAccount) error {
		snapshot = a
		if phone {
			m := a.Kyce[id]
			if m == nil || m.Grant != in.Grant {
				return errPersonalDenied
			}
			if in.Turns != nil {
				for i := range in.Turns {
					t := &in.Turns[i]
					if !personalIDPattern.MatchString(t.Thread) || !personalIDPattern.MatchString(t.ID) || len(t.Answer) > 1000000 || len(t.Question) > 120000 || len(t.Title) > 300 || (t.Kind != "" && t.Kind != "incoming") {
						return errPersonalInvalid
					}
					t.Device = id
					t.ID = "ky-" + personalDigest([]string{id, t.ID})
				}
				if err := s.kyceWriteArchive(root, u, id, kyceArchive{Grant: in.Grant, Turns: in.Turns}); err != nil {
					return err
				}
			}
		}
		var err error
		out, err = s.kyceTurns(root, u, a, id)
		return err
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	if phone {
		for _, j := range snapshot.Jobs {
			if j.Request.ChatID == "" || j.Status != "done" || j.Request.Tool != "chat.ask" || j.Result == nil || !s.personalRedact(r.Context(), u, snapshot, &j) {
				continue
			}
			out = append(out, kyceTurn{ID: "nas-" + j.ID, Thread: j.Request.ChatID, Question: j.Request.Prompt, Answer: j.Result.Text, Time: j.Created.UnixMilli(), Device: "TitanOS"})
		}
	}
	digest := personalDigest(out)
	// "sealed" tells Kyce 0.21+ that this archive is encrypted, so it may
	// send messenger conversations too; 1.87 stored them in the clear and
	// never said so.
	if digest == in.Known {
		writeJSON(w, 200, map[string]any{"digest": digest, "sealed": true})
		return
	}
	writeJSON(w, 200, map[string]any{"turns": out, "digest": digest, "sealed": true})
}

// A mobile conversation can continue as a NAS conversation under the
// same identifier. Only threads from paired devices may be adopted.
func (s *Server) kyceAdopt(u auth.User, chat string) bool {
	if chat == "" {
		return false
	}
	var exists bool
	_ = s.personalTxnRoot(u, false, func(root *os.Root, a *personalAccount) error {
		turns, err := s.kyceTurns(root, u, a, "")
		exists = slices.ContainsFunc(turns, func(t kyceTurn) bool { return t.Thread == chat })
		return err
	})
	return exists
}

func (s *Server) kycePrevious(u auth.User, chat string, at time.Time) string {
	var text string
	_ = s.personalTxnRoot(u, false, func(root *os.Root, a *personalAccount) error {
		turns, err := s.kyceTurns(root, u, a, "")
		for _, t := range turns {
			if t.Thread == chat && t.Time <= at.UnixMilli() {
				text += time.UnixMilli(t.Time).Format(time.RFC3339) + " · " + personalLimitText(t.Question, 500) + "\n" + personalLimitText(t.Answer, 1400) + "\n"
				if len(text) > 7000 {
					text = text[len(text)-6000:]
				}
			}
		}
		return err
	})
	return text
}

// A revoked device is already excluded by Device checks, even when the
// storage volume is unavailable during this best-effort cleanup.
func (s *Server) forgetKyce(u auth.User, id string) error {
	return s.personalTxnRoot(u, true, func(root *os.Root, a *personalAccount) error {
		delete(a.Kyce, id)
		for _, name := range []string{kyceFile(u, id), kyceSealedFile(u, id)} {
			if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	})
}
