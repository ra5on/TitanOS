package api

import (
	"net/http"
	"slices"
	"sync"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
)

// An instance names the Home Assistant entities whose changes it wants in
// its event feed (PUT v1/watch). titand follows them with the watcher it
// has anyway (homeassistant.Manager.SetWatchedFor) and adds each change as
// an event "ha_state" of source "home" for the accounts that watch it. The
// lists stay in RAM: after a restart of titand the instance sends its list
// again, as it notices by the numbers of the feed starting anew.

// kyceWatchMax is how many entities one instance follows.
const kyceWatchMax = 50

type kyceWatches struct {
	mu     sync.Mutex
	by     map[string][]string
	hooked *homeassistant.Manager
}

// kyceWatchConn is the connection instances watch on: the first one.
func (s *Server) kyceWatchConn() *homeassistant.Manager {
	if hub := s.haHub(); hub != nil {
		return hub.Primary()
	}
	return nil
}

// kyceWatchRoute is GET and PUT …/v1/watch.
func (s *Server) kyceWatchRoute(w http.ResponseWriter, r *http.Request, u auth.User) {
	if s.kyceChoice(u, "home", kyceActRead) == "never" {
		kyceFail(w, errKyceDenied)
		return
	}
	m := s.kyceWatchConn()
	if m == nil {
		writeError(w, http.StatusConflict, "kyce_no_homeassistant", "no Home Assistant connection")
		return
	}
	if r.Method == http.MethodPut {
		var in struct {
			Entities []string `json:"entities"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		list := slices.Compact(slices.Sorted(slices.Values(in.Entities)))
		for _, e := range list {
			if !homeassistant.ValidEntity(e) {
				writeError(w, http.StatusBadRequest, "kyce_failed", "not an entity: "+e)
				return
			}
		}
		if len(list) > kyceWatchMax {
			writeError(w, http.StatusBadRequest, "kyce_failed", "at most 50 entities")
			return
		}
		s.kyceWatch.mu.Lock()
		if s.kyceWatch.by == nil {
			s.kyceWatch.by = map[string][]string{}
		}
		if len(list) == 0 {
			delete(s.kyceWatch.by, u.Name)
		} else {
			s.kyceWatch.by[u.Name] = list
		}
		if s.kyceWatch.hooked != m {
			m.OnTransition(s.kyceOnHA)
			s.kyceWatch.hooked = m
		}
		s.kyceWatch.mu.Unlock()
		m.SetWatchedFor(homeassistant.WatchKyce+u.Name, list)
	}
	s.kyceWatch.mu.Lock()
	list := slices.Clone(s.kyceWatch.by[u.Name])
	s.kyceWatch.mu.Unlock()
	if list == nil {
		list = []string{}
	}
	connected, _ := m.WatchStatus()
	writeJSON(w, http.StatusOK, map[string]any{"entities": list, "connected": connected})
}

// kyceOnHA records a change of a watched entity for the accounts whose
// instance follows it.
func (s *Server) kyceOnHA(t homeassistant.Transition) {
	s.kyceWatch.mu.Lock()
	var to []string
	for name, list := range s.kyceWatch.by {
		if _, ok := slices.BinarySearch(list, t.Entity); ok {
			to = append(to, name)
		}
	}
	s.kyceWatch.mu.Unlock()
	if len(to) == 0 {
		return
	}
	s.kyceEv.add(kyceEvent{Time: t.Time, Source: "home", Kind: "ha_state", Entity: t.Entity, Previous: t.From, State: t.To, to: to})
}
