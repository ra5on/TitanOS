package api

import (
	"encoding/json"
	"errors"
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
}
type kyceArchive struct {
	Grant string     `json:"grant"`
	Turns []kyceTurn `json:"turns"`
}

func kyceFile(u auth.User, id string) string {
	return "kyce-" + personalDigest([]string{personalKey(u), id}) + ".json"
}

func (s *Server) kyceTurns(root *os.Root, u auth.User, a *personalAccount, exclude string) ([]kyceTurn, error) {
	out := []kyceTurn{}
	for id, m := range a.Kyce {
		if !m.Chats || id == exclude || s.appDevices == nil {
			continue
		}
		if _, err := s.appDevices.Device(u, id); err != nil {
			continue
		}
		var archive kyceArchive
		err := volumedata.ReadJSON(root, kyceFile(u, id), &archive, 24<<20)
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
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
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
			if m == nil || m.Grant != in.Grant || !m.Chats {
				return errPersonalDenied
			}
			if in.Turns != nil {
				for i := range in.Turns {
					t := &in.Turns[i]
					if !personalIDPattern.MatchString(t.Thread) || !personalIDPattern.MatchString(t.ID) || len(t.Answer) > 1000000 || len(t.Question) > 120000 {
						return errPersonalInvalid
					}
					t.Device = id
					t.ID = "ky-" + personalDigest([]string{id, t.ID})
				}
				buf, err := json.Marshal(kyceArchive{Grant: in.Grant, Turns: in.Turns})
				if err != nil {
					return err
				}
				if len(buf) >= 24<<20 {
					return errPersonalFull
				}
				if err = volumedata.Write(root, kyceFile(u, id), buf); err != nil {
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
	if digest == in.Known {
		writeJSON(w, 200, map[string]string{"digest": digest})
		return
	}
	writeJSON(w, 200, map[string]any{"turns": out, "digest": digest})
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
		if err := root.Remove(kyceFile(u, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}
