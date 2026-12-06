package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appdevices"
)

// A browser and a phone rendezvous on the authenticated node. Job traffic
// is ephemeral: neither reconnects nor a titand restart replay a command.
type kyceCall struct {
	Hold    bool            `json:"hold,omitempty"`
	Claimed bool            `json:"claimed"`
	Created int64           `json:"created"`
	ID      string          `json:"id"`
	Method  string          `json:"method"`
	Args    json.RawMessage `json:"args"`
	Expires int64           `json:"expires"`
	Granted string          `json:"granted"`
}
type kyceReply struct {
	Command *kyceCall       `json:"command,omitempty"`
	ID      string          `json:"id"`
	Value   json.RawMessage `json:"value"`
	Error   string          `json:"error,omitempty"`
}
type kycePeer struct {
	seen    time.Time
	grant   string
	wake    chan struct{}
	calls   chan kyceCall
	answers map[string]chan kyceReply
}
type kyceHub struct {
	sync.Mutex
	peers map[string]*kycePeer
}

func kyceMethod(name string) bool {
	switch name {
	case "state", "thread", "threads", "jobs", "job", "conversation", "cancel",
		"contacts", "capabilities", "autolog", "waiting", "battery", "deviceStatus", "defaultApps",
		"homeDevices", "homeRefresh", "memories", "editMemory", "docs", "body", "lookup", "note", "fact",
		"projects", "saveProject", "checkItem", "nudged", "nudge", "plans", "license", "licenses", "saveAgent":
		return true
	}
	return false
}

func (s *Server) registerKyce(mux *routeMux) {
	hub := &kyceHub{peers: map[string]*kycePeer{}}
	register := func(route string, phone bool) {
		mux.HandleFunc(route, s.personalBrowser(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			u := currentUser(r)
			ses, ok := s.sessionStore().Get(s.authArea().sessionToken(r))
			denied := func() { writeError(w, 403, "kyce_denied", "Kyce access denied") }
			if !ok || ses.User != u.Name || s.appDevices == nil {
				denied()
				return
			}

			id := r.PathValue("id")
			if phone {
				id = ses.Device
				if id == "" {
					denied()
					return
				}
			} else if ses.Device != "" {
				d, err := s.appDevices.Device(u, ses.Device)
				if err != nil || (d.App != "titanos" && !(d.App == appdevices.KyceApp && route == "POST /api/v1/kyce/chats")) {
					denied()
					return
				}
			}
			if id != "" {
				d, err := s.appDevices.Device(u, id)
				if err != nil || d.App != appdevices.KyceApp {
					denied()
					return
				}
			}
			key := personalKey(u) + "/"
			if r.Method == "GET" {
				list, err := s.appDevices.List(u)
				if err != nil {
					denied()
					return
				}
				out := []map[string]any{}
				hub.Lock()
				for _, d := range list {
					if d.App != appdevices.KyceApp {
						continue
					}
					p := hub.peers[key+d.ID]
					out = append(out, map[string]any{"id": d.ID, "name": d.Name, "online": p != nil && time.Since(p.seen) < 35*time.Second})
				}
				hub.Unlock()
				writeJSON(w, 200, out)
				return
			}
			key += id
			if route == "POST /api/v1/kyce/source" {
				s.kyceSource(w, r)
				return
			}
			if route == "POST /api/v1/kyce/chats" || route == "POST /api/v1/kyce/history" {
				s.kyceChats(w, r, id, phone)
				return
			}
			if route == "POST /api/v1/kyce/model" {
				s.kyceModel(w, r)
				return
			}
			if route == "POST /api/v1/kyce/sync" || route == "POST /api/v1/kyce/queue/{id}" {
				if s.kyceSync(w, r, id, phone) {
					hub.Lock()
					if p := hub.peers[key]; p != nil {
						select {
						case p.wake <- struct{}{}:
						default:
						}
					}
					hub.Unlock()
				}
				return
			}
			switch route {
			case "POST /api/v1/kyce/poll":
				var input struct {
					Grant string `json:"grant"`
				}
				if !readJSON(w, r, &input) {
					return
				}
				if len(input.Grant) != 36 {
					denied()
					return
				}
				hub.Lock()
				for k, v := range hub.peers {
					if time.Since(v.seen) > time.Minute {
						delete(hub.peers, k)
					}
				}
				p := hub.peers[key]
				if p == nil || p.grant != input.Grant {
					p = &kycePeer{grant: input.Grant, wake: make(chan struct{}, 1), calls: make(chan kyceCall), answers: map[string]chan kyceReply{}}
					hub.peers[key] = p
				}
				p.seen = time.Now()
				hub.Unlock()
				select {
				case <-r.Context().Done():
					return
				case <-p.wake:
					writeJSON(w, 200, map[string]bool{"sync": true})
				case <-time.After(19 * time.Second):
					writeJSON(w, 200, struct{}{})
				case call := <-p.calls:
					// Recheck session and device after the long wait, including revocation.
					_, ok := s.sessionStore().Get(s.authArea().sessionToken(r))
					_, err := s.appDevices.Device(u, id)
					if !ok || err != nil {
						denied()
						return
					}
					writeJSON(w, 200, call)
				}
			case "POST /api/v1/kyce/reply":
				var reply kyceReply
				r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
				if !readJSONBody(w, r, &reply) {
					return
				}
				hub.Lock()
				if p := hub.peers[key]; p != nil {
					if ch := p.answers[reply.ID]; ch != nil {
						ch <- reply
						delete(p.answers, reply.ID)
					}
				}
				hub.Unlock()
				writeJSON(w, 200, struct{}{})
			default:
				var input struct {
					Method string          `json:"method"`
					Args   json.RawMessage `json:"args"`
				}
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if !readJSONBody(w, r, &input) {
					return
				}
				if !kyceMethod(input.Method) || len(input.Args) == 0 || input.Args[0] != '{' {
					denied()
					return
				}
				if input.Method == "saveAgent" || input.Method == "saveProject" || input.Method == "editMemory" || input.Method == "note" || input.Method == "fact" || input.Method == "checkItem" {
					err := s.personalTxn(u, false, func(a *personalAccount) error {
						if a.Settings.Paused || a.Settings.Kill != nil {
							return errPersonalDenied
						}
						return nil
					})
					if err != nil {
						personalRespond(w, nil, err)
						return
					}
				}
				hub.exchange(w, r, key, input.Method, input.Args)
			}
		}))
	}
	register("GET /api/v1/kyce/devices", false)
	register("POST /api/v1/kyce/devices/{id}", false)
	register("POST /api/v1/kyce/poll", true)
	register("POST /api/v1/kyce/reply", true)
	register("POST /api/v1/kyce/history", true)
	register("POST /api/v1/kyce/chats", false)
	register("POST /api/v1/kyce/source", true)
	register("POST /api/v1/kyce/model", true)
	register("POST /api/v1/kyce/sync", true)
	register("POST /api/v1/kyce/queue/{id}", false)
	mux.HandleFunc("GET /api/v1/kyce/storage", s.requireAdmin(s.handleKyceStorage))
	mux.HandleFunc("PUT /api/v1/kyce/storage", s.requireAdmin(s.handleKyceStorageSet))
}

func (h *kyceHub) exchange(w http.ResponseWriter, r *http.Request, key, method string, args json.RawMessage) {
	h.Lock()
	p := h.peers[key]
	if p == nil || time.Since(p.seen) > 35*time.Second || len(p.answers) >= 16 {
		h.Unlock()
		writeError(w, 409, "kyce_offline", "Phone unavailable")
		return
	}
	id := rand.Text()
	ch := make(chan kyceReply, 1)
	p.answers[id] = ch
	h.Unlock()
	defer func() { h.Lock(); delete(p.answers, id); h.Unlock() }()
	deadline := time.Now().Add(15 * time.Second)
	timeout := time.After(time.Until(deadline))
	select {
	case p.calls <- kyceCall{ID: id, Method: method, Args: args, Expires: deadline.UnixMilli(), Granted: p.grant}:
	case <-r.Context().Done():
		return
	case <-timeout:
		writeError(w, 409, "kyce_offline", "Not handed to phone")
		return
	}
	select {
	case reply := <-ch:
		writeJSON(w, 200, reply)
	case <-r.Context().Done():
		return
	case <-timeout:
		writeError(w, 409, "kyce_unknown", "Outcome unknown. Check on phone before retrying.")
	}
}
