package cluster

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// The accounts of the admin node go to every node. A change there gets a
// new version (time and node) and goes to all others; a node takes over a
// change when its version is newer than the one it knows. Every minute the
// admin node compares the versions, so that a node that was away catches
// up. The own accounts of the other nodes stay with them.

// accountHash identifies the content of an account, without the Linux user
// number, which every node keeps for itself.
func accountHash(user auth.User) string {
	user.UID = 0
	// Old peers hash the same account JSON. Grant metadata is versioned
	// separately so newer nodes can still observe a revoke/regrant cycle.
	user.AccessRevision, user.LocalAccessStamp, user.LocalSince = 0, "", time.Time{}
	data, _ := json.Marshal(user)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// The empty string denotes a legacy peer; "0" is an upgraded account that
// has not changed grants. The value form preserves AccountVersion equality.
func accountGrantRevision(u auth.User) string { return strconv.FormatUint(u.AccessRevision, 10) }

// accountRecord is an account sent to another node.
type accountRecord struct {
	Name    string         `json:"name"`
	Version AccountVersion `json:"version"`
	User    *auth.User     `json:"user,omitempty"` // nil when removed
}

// AccountChanged is called for every account written or removed on this
// node (auth.Users.Changed).
func (m *Manager) AccountChanged(name string) {
	if !m.IsAdmin() {
		return
	}
	if m.noteLocal(name, true) {
		m.pushAccount(context.Background(), name)
	}
}

// ShareAccount makes an account that stayed local on this admin node
// (State.KeptLocal) an account of the cluster: from now on it is handed
// out like the others, and an account of the same name on another node
// is replaced by it. Only someone at this node decides that; a hand-over
// of the role never does.
func (m *Manager) ShareAccount(ctx context.Context, name string) error {
	if !m.IsAdmin() {
		return ErrNotPermitted
	}
	if !m.accountsLoaded() {
		return ErrNotLoaded
	}
	if _, exists := m.Users.Get(name); !exists {
		return ErrInvalid
	}
	m.settleAdminAccounts()
	m.mu.Lock()
	if m.state == nil || !slices.Contains(m.state.KeptLocal, name) {
		m.mu.Unlock()
		return ErrInvalid
	}
	next := cloneState(m.state)
	next.KeptLocal = slices.DeleteFunc(next.KeptLocal, func(n string) bool { return n == name })
	err := m.saveLocked(next, m.secrets)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if m.noteLocal(name, false) {
		m.pushAccount(ctx, name)
	}
	return nil
}

// accountsLoaded reports whether the accounts of this NAS were read. While
// they were not (one unreadable account file fails the whole load, and
// titand keeps running), "the account is not there" means nothing.
func (m *Manager) accountsLoaded() bool {
	if l, ok := m.Users.(interface{ Loaded() bool }); ok {
		return l.Loaded()
	}
	return true
}

// noteLocal gives the account a new version if it differs from what the
// cluster knows of it. It reports whether it did. removed says that the
// account was removed here just now (AccountChanged); only then does an
// account that is missing become a deletion for the whole cluster. The
// regular look (syncAccounts) never makes one: accounts that could not be
// read would otherwise be deleted on every node, with their sessions,
// tokens and rights on the shares.
func (m *Manager) noteLocal(name string, removed bool) bool {
	if !m.accountsLoaded() {
		return false
	}
	m.settleAdminAccounts()
	m.pushing.Lock()
	defer m.pushing.Unlock()
	user, exists := m.Users.Get(name)
	if !exists && !removed {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil {
		return false
	}
	if slices.Contains(m.state.KeptLocal, name) {
		if !exists {
			// Deleted here: the name is free for the cluster again.
			next := cloneState(m.state)
			next.KeptLocal = slices.DeleteFunc(next.KeptLocal, func(n string) bool { return n == name })
			if err := m.saveLocked(next, m.secrets); err != nil {
				slog.Error("cluster: local account not forgotten", "user", name, "err", err)
			}
		}
		return false
	}
	known, had := m.state.Accounts[name]
	switch {
	case exists && had && !known.Deleted && known.Hash == accountHash(user) && known.GrantRevision == accountGrantRevision(user):
		return false
	case !exists && (!had || known.Deleted):
		return false
	}
	v := AccountVersion{Time: time.Now().UnixNano(), Node: m.self.ID}
	if exists {
		v.Hash = accountHash(user)
		v.GrantRevision = accountGrantRevision(user)
	} else {
		v.Deleted = true
	}
	// A clock behind the last change must not lose this one.
	if had && !v.newer(known) {
		v.Time = known.Time + 1
	}
	next := cloneState(m.state)
	next.Accounts[name] = v
	if err := m.saveLocked(next, m.secrets); err != nil {
		slog.Error("cluster: version of the account not saved", "user", name, "err", err)
		return false
	}
	return true
}

// record returns the account as it goes to another node.
func (m *Manager) record(name string) (accountRecord, bool) {
	m.mu.Lock()
	var v AccountVersion
	ok := false
	if m.state != nil { // nil after leaving meanwhile
		v, ok = m.state.Accounts[name]
	}
	m.mu.Unlock()
	if !ok {
		return accountRecord{}, false
	}
	rec := accountRecord{Name: name, Version: v}
	if !v.Deleted {
		user, exists := m.Users.Get(name)
		if !exists {
			return accountRecord{}, false
		}
		user.LocalAccessStamp, user.LocalSince = "", time.Time{}
		rec.User = &user
	}
	return rec, true
}

// settleAdminAccounts decides once, after this node became the admin node
// by a handover, which of its accounts are the cluster's. Those the cluster
// already held go on as before. Accounts that only this node had (made here
// before or after it joined, never taken over) stay local: a handover moves
// the role, it must not push one node's private accounts onto every node
// and over accounts of the same name there. An account made on the admin
// node afterwards is a cluster account as always. The node that founded
// the cluster (no handover yet) keeps all its accounts in the cluster.
func (m *Manager) settleAdminAccounts() {
	if !m.accountsLoaded() {
		return
	}
	users := m.Users.List()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil || m.adminLocked() != m.self.ID || m.state.AccountsGen == m.state.AdminGen {
		return
	}
	next := cloneState(m.state)
	next.AccountsGen = next.AdminGen
	for _, u := range users {
		if _, had := next.Accounts[u.Name]; !had && !slices.Contains(next.KeptLocal, u.Name) {
			next.KeptLocal = append(next.KeptLocal, u.Name)
		}
	}
	if err := m.saveLocked(next, m.secrets); err != nil {
		slog.Error("cluster: accounts of the new admin node not settled", "err", err)
		return
	}
	if len(next.KeptLocal) > 0 {
		slog.Info("cluster: this node is the admin node now; its own accounts stay local", "accounts", next.KeptLocal)
	}
}

// pushAccount sends one account to all other nodes.
func (m *Manager) pushAccount(ctx context.Context, name string) {
	rec, ok := m.record(name)
	if !ok {
		return
	}
	for _, n := range m.others() {
		if err := m.call(ctx, n, "POST", "/api/v1/cluster/peer/accounts", "", []accountRecord{rec}, nil); err != nil {
			slog.Info("cluster: account not passed on yet", "user", name, "node", n.Name, "err", err)
		}
	}
}

// takeAccounts takes over the accounts another node sent that are newer
// than those here.
func (m *Manager) takeAccounts(records []accountRecord) error {
	m.pushing.Lock()
	defer m.pushing.Unlock()
	for _, rec := range records {
		m.mu.Lock()
		if m.state == nil {
			m.mu.Unlock()
			return ErrNoCluster
		}
		known, had := m.state.Accounts[rec.Name]
		m.mu.Unlock()
		if had && !rec.Version.newer(known) {
			continue
		}
		if rec.Version.Deleted {
			if !had {
				// The cluster never held this account here: an account of that
				// name on this node is its own (created here, never taken
				// over). A note that it was deleted elsewhere does not remove it.
				if slices.ContainsFunc(m.Users.List(), func(u auth.User) bool { return u.Name == rec.Name }) {
					slog.Info("cluster: deleted account of the cluster has a local namesake, which stays", "user", rec.Name)
					continue
				}
			}
			before, existed, err := m.Users.Forget(rec.Name)
			if err != nil {
				slog.Error("cluster: account not removed", "user", rec.Name, "err", err)
				continue
			}
			if existed && m.Applied != nil {
				m.Applied(before, true, auth.User{}, true)
			}
		} else {
			if rec.User == nil || rec.User.Name != rec.Name || accountHash(*rec.User) != rec.Version.Hash {
				continue
			}
			// Never held here: an account of the name is this node's own.
			if m.importAccount(*rec.User, rec.Version, !had) != nil {
				continue
			}
		}
		m.mu.Lock()
		if m.state != nil {
			next := cloneState(m.state)
			next.Accounts[rec.Name] = rec.Version
			if err := m.saveLocked(next, m.secrets); err != nil {
				slog.Error("cluster: version of the account not saved", "user", rec.Name, "err", err)
			}
		}
		m.mu.Unlock()
	}
	return nil
}

// versions returns the versions of all accounts this node knows.
func (m *Manager) versions() map[string]AccountVersion {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]AccountVersion{}
	if m.state != nil {
		for k, v := range m.state.Accounts {
			out[k] = v
		}
	}
	return out
}

// syncAccounts notes changes made here while the cluster did not look (an
// older titand, the local console), then sends every node the accounts it
// is behind on.
func (m *Manager) syncAccounts(ctx context.Context) {
	if !m.IsAdmin() {
		return
	}
	names := map[string]bool{}
	for _, u := range m.Users.List() {
		names[u.Name] = true
	}
	for name := range m.versions() {
		names[name] = true
	}
	if !m.accountsLoaded() {
		return
	}
	m.settleAdminAccounts()
	for name := range names {
		m.noteLocal(name, false)
	}
	mine := m.versions()
	for _, n := range m.others() {
		var theirs map[string]AccountVersion
		if err := m.call(ctx, n, "GET", "/api/v1/cluster/peer/accounts", "", nil, &theirs); err != nil {
			continue
		}
		var send []accountRecord
		for name, v := range mine {
			if t, ok := theirs[name]; !ok || v.newer(t) {
				if rec, ok := m.record(name); ok {
					send = append(send, rec)
				}
			}
		}
		if len(send) > 0 {
			if err := m.call(ctx, n, "POST", "/api/v1/cluster/peer/accounts", "", send, nil); err != nil {
				slog.Info("cluster: accounts not passed on yet", "node", n.Name, "err", err)
			}
		}
	}
}

// clusterAccounts returns the accounts of this node that the cluster has:
// on the admin node all of them, elsewhere those that came from it. state
// nil means the current one.
func (m *Manager) clusterAccounts(state *State) []auth.User {
	m.mu.Lock()
	if state == nil {
		state = m.state
	}
	admin := state != nil && adminOf(state) == m.self.ID
	known := map[string]bool{}
	var local []string
	if state != nil {
		for name, v := range state.Accounts {
			known[name] = !v.Deleted
		}
		local = slices.Clone(state.KeptLocal)
	}
	m.mu.Unlock()
	var out []auth.User
	for _, u := range m.Users.List() {
		if (admin && !slices.Contains(local, u.Name)) || known[u.Name] {
			u.LocalAccessStamp, u.LocalSince = "", time.Time{}
			out = append(out, u)
		}
	}
	return out
}
