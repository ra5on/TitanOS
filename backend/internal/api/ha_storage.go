package api

// Storage for Home Assistant (owner request of 29 Oct 2026): shares of
// this NAS (or folders in them) that Home Assistant OS mounts as network
// storage for its backups, its media or as shares for add-ons. One account
// of its own serves all entries. TitanOS makes the share or gives the
// account access to one that exists, can enter each entry in Home Assistant
// itself (Supervisor, through the connection under Settings › Home
// Assistant) and watches that backups keep arriving. The password of the
// account is shown once and kept nowhere but in the account itself.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
	"github.com/ra5on/TitanOS/backend/internal/shares"
)

const haStorageFile = "homeassistant/storage.json"

// haStorage is what was set up; older titand ignore the file.
type haStorage struct {
	// Account mounts every entry; it was made for Home Assistant.
	Account string    `json:"account"`
	Server  string    `json:"server"`
	Entries []haEntry `json:"entries"`
}

// haEntry is one share (or folder in it) Home Assistant mounts.
type haEntry struct {
	Share string `json:"share"`
	// Folder is a folder in the share Home Assistant gets instead of the
	// whole share (slash separated, empty: all of it).
	Folder string `json:"folder,omitempty"`
	// Existing: the share was there before; the account was only given
	// access to it.
	Existing bool      `json:"existing,omitempty"`
	ReadOnly bool      `json:"readOnly,omitempty"`
	Usage    string    `json:"usage"`
	Mount    string    `json:"mount"`
	Created  time.Time `json:"created"`
	// MaxAgeDays: a notice when no backup of Home Assistant arrived on the
	// share for this long; 0 is off. Only for usage backup.
	MaxAgeDays int `json:"maxAgeDays"`
}

// place is the share or share/folder of an entry.
func (e haEntry) place() string { return path.Join(e.Share, e.Folder) }

// haBackupState is what the last look at the backups found; RAM only.
type haBackupState struct {
	Checked  time.Time `json:"checked"`
	Latest   time.Time `json:"latest,omitzero"`
	Name     string    `json:"name,omitempty"`
	Error    string    `json:"error,omitempty"`
	Overdue  bool      `json:"overdue"`
	notified bool
}

type haStorageState struct {
	// edit orders the changes of the setup (add, change, remove, enter
	// again): each reads it, changes accounts and shares and saves it, and
	// two at once would lose one's entry. Taken before mu.
	edit   sync.Mutex
	mu     sync.Mutex
	loaded bool
	setup  *haStorage
	// backups by mount name.
	backups map[string]*haBackupState
	// check wakes the watcher, e.g. after the setup changed.
	check chan struct{}
}

// haResult says what Home Assistant made of one entry.
type haResult struct {
	Mount string `json:"mount"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// haStorageFileOf is where the storage of a connection is kept: the first
// one's in storage.json as before, every other one's in a file of its own
// that older versions do not know (they would take it for the first one's).
func haStorageFileOf(id string) string {
	if id == "" || id == homeassistant.PrimaryID {
		return haStorageFile
	}
	return "homeassistant/connections/" + id + "-storage.json"
}

// haStoreOf is the storage state of a connection.
func (hass haArea) haStoreOf(id string) *haStorageState {
	if id == "" || id == homeassistant.PrimaryID {
		return hass.first
	}
	hass.storesMu.Lock()
	defer hass.storesMu.Unlock()
	if *hass.stores == nil {
		*hass.stores = map[string]*haStorageState{}
	}
	st := (*hass.stores)[id]
	if st == nil {
		st = &haStorageState{}
		(*hass.stores)[id] = st
	}
	return st
}

// forgetHAStorage drops the storage of a removed connection. Accounts and
// shares stay as they are; the owner removes them like any other.
func (hass haArea) forgetHAStorage(id string) {
	if id == "" || id == homeassistant.PrimaryID {
		return
	}
	if err := hass.store.Remove(haStorageFileOf(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("storage of a removed Home Assistant connection left on the stick", "connection", id, "err", err)
	}
	hass.storesMu.Lock()
	delete(*hass.stores, id)
	hass.storesMu.Unlock()
}

func (hass haArea) haStorage(id string) (*haStorage, error) {
	st := hass.haStoreOf(id)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.loaded {
		var setup haStorage
		err := hass.store.ReadJSON(haStorageFileOf(id), &setup)
		switch {
		case err == nil:
			st.setup = &setup
		case errors.Is(err, fs.ErrNotExist):
		default:
			return nil, err
		}
		st.loaded = true
	}
	if st.setup == nil {
		return nil, nil
	}
	copy := *st.setup
	copy.Entries = slices.Clone(st.setup.Entries)
	return &copy, nil
}

func (hass haArea) saveHAStorage(id string, setup *haStorage) error {
	st := hass.haStoreOf(id)
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := hass.store.WriteJSON(haStorageFileOf(id), setup); err != nil {
		return err
	}
	st.setup, st.loaded = setup, true
	// Backup states of entries that are gone go with them.
	for mount := range st.backups {
		if !slices.ContainsFunc(setup.Entries, func(e haEntry) bool { return e.Mount == mount }) {
			delete(st.backups, mount)
		}
	}
	select {
	case hass.first.check <- struct{}{}:
	default:
	}
	return nil
}

func (hass haArea) handleHAStorage(w http.ResponseWriter, r *http.Request) {
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return
	}
	st := hass.haStoreOf(ha.ID())
	setup, err := hass.haStorage(ha.ID())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "config_unavailable", "the settings are not readable from /config")
		return
	}
	type entryView struct {
		haEntry
		Backup *haBackupState `json:"backup,omitempty"`
	}
	entries := []entryView{}
	account, server := "", hass.haServerAddress(r)
	if setup != nil {
		account = setup.Account
		if setup.Server != "" {
			server = setup.Server
		}
		st.mu.Lock()
		for _, e := range setup.Entries {
			view := entryView{haEntry: e}
			if b := st.backups[e.Mount]; b != nil && e.Usage == "backup" {
				copy := *b
				view.Backup = &copy
			}
			entries = append(entries, view)
		}
		st.mu.Unlock()
	}
	active := ha.Active()
	// The shares to choose from: those on a mounted volume, by name.
	mounted := hass.storage.Mounted()
	if mounted == nil {
		mounted = []string{}
	}
	choices := []map[string]string{}
	for _, share := range hass.shares.List() {
		if slices.Contains(mounted, share.Volume) && share.SMB {
			choices = append(choices, map[string]string{"name": share.Name, "volume": share.Volume})
		}
	}
	// accountMissing: the account was deleted (Settings › Users); the next
	// entry or entering everything again makes it anew.
	missing := false
	if account != "" {
		_, exists := hass.users.Get(account)
		missing = !exists
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": account, "server": server, "entries": entries,
		"volumes": mounted, "shares": choices, "homeAssistant": active, "accountMissing": missing})
}

// handleHAStorageAdd adds an entry: a new share or one that exists, a
// folder in it, the use. The first entry makes the account. Entered in
// Home Assistant directly, the account gets a new password, which is the
// answer's (once) and goes to every entry there; that is why it needs a
// person at a web session.
func (hass haArea) handleHAStorageAdd(w http.ResponseWriter, r *http.Request) {
	if !hass.webSession(w, r) {
		return
	}
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return
	}
	var req struct {
		// Account names the account of the first entry only.
		Account  string `json:"account"`
		Volume   string `json:"volume"`
		Share    string `json:"share"`
		Usage    string `json:"usage"`
		QuotaGiB uint64 `json:"quotaGiB"`
		// QuotaBytes is the limit in bytes as the web UI sends it (decimal
		// GB, since 0.41.0); it wins over QuotaGiB, which stays for other
		// API clients.
		QuotaBytes uint64 `json:"quotaBytes"`
		Register   bool   `json:"register"`
		// Existing uses a share that is there already; Folder a folder in
		// it; ReadOnly gives the account (and Home Assistant) reading only.
		Existing bool   `json:"existing"`
		Folder   string `json:"folder"`
		ReadOnly bool   `json:"readOnly"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	noteTarget(r, path.Join(req.Share, req.Folder))
	if !homeassistant.ValidUsage(req.Usage) {
		writeError(w, http.StatusBadRequest, "ha_storage_usage", "usage must be backup, media or share")
		return
	}
	edit := &hass.haStoreOf(ha.ID()).edit
	edit.Lock()
	defer edit.Unlock()
	if req.ReadOnly && req.Usage == "backup" {
		writeError(w, http.StatusBadRequest, "ha_storage_read_only", "backups need to write")
		return
	}
	setup, err := hass.haStorage(ha.ID())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "config_unavailable", "the settings are not readable from /config")
		return
	}
	if req.Register && !ha.Active() {
		writeError(w, http.StatusConflict, "ha_not_connected", "Home Assistant is not connected")
		return
	}
	var existing shares.Share
	if req.Existing {
		var ok bool
		if existing, ok = hass.findShare(req.Share); !ok {
			writeError(w, http.StatusNotFound, "share_not_found", "no such share")
			return
		}
		req.Volume = existing.Volume
	} else if req.Folder != "" {
		writeError(w, http.StatusBadRequest, "ha_storage_folder", "a folder only goes with a share that exists")
		return
	}
	folder, ok := haFolder(req.Folder)
	if !ok || folder != "" && !hass.haFolderExists(existing, folder) {
		writeError(w, http.StatusBadRequest, "ha_storage_folder", "the folder does not exist in the share")
		return
	}
	entry := haEntry{
		Share: req.Share, Folder: folder, Existing: req.Existing, ReadOnly: req.ReadOnly, Usage: req.Usage,
		Mount: homeassistant.MountName(path.Join(req.Share, folder)), Created: time.Now().UTC().Truncate(time.Second),
	}
	if req.Usage == "backup" {
		entry.MaxAgeDays = 3
	}
	newAccount := setup == nil
	restore := false
	if newAccount {
		if _, exists := hass.users.Get(req.Account); exists {
			writeError(w, http.StatusConflict, "ha_storage_account_exists", "an account of this name exists; choose another name")
			return
		}
		setup = &haStorage{Account: req.Account}
	} else if slices.ContainsFunc(setup.Entries, func(e haEntry) bool { return e.Mount == entry.Mount }) {
		writeError(w, http.StatusConflict, "ha_storage_entry_exists", "Home Assistant has this share or folder already")
		return
	} else {
		_, exists := hass.users.Get(setup.Account)
		restore = !exists
	}
	setup.Server = hass.haServerAddress(r)

	// A new password whenever there is something to tell Home Assistant,
	// and always for a new account.
	password := ""
	if newAccount || restore || req.Register {
		password = haPassword()
	}
	if newAccount {
		if _, err := hass.users.Create(setup.Account, password, auth.RoleUser); err != nil {
			writeAccountError(w, err)
			return
		}
	}
	if restore {
		if err := hass.haRestoreAccount(setup, password); err != nil {
			writeShareError(w, err)
			return
		}
	}
	undo := func() {
		if !newAccount && !restore {
			return
		}
		// Nothing half: the account was only for this.
		hass.haDropAccount(setup.Account)
	}
	access := shares.ReadWrite
	if req.ReadOnly {
		access = shares.ReadOnly
	}
	if req.Existing {
		err = hass.haGrant(existing, setup.Account, access)
	} else {
		err = hass.shares.Create(shares.Share{
			Name: req.Share, Volume: req.Volume, SMB: true,
			Access: map[string]string{setup.Account: access},
			Quota:  haQuota(req.QuotaBytes, req.QuotaGiB),
		}, hass.storage.Names(), hass.userNames())
	}
	if err != nil {
		undo()
		writeShareError(w, err)
		return
	}
	setup.Entries = append(setup.Entries, entry)
	if err := hass.saveHAStorage(ha.ID(), setup); err != nil {
		// Nothing half: a share made for this entry goes again (its folder
		// stays, as when a share is deleted), and so does an account made
		// for it; otherwise the next try finds "account exists".
		if !req.Existing {
			if derr := hass.shares.Delete(req.Share); derr != nil {
				slog.Warn("share for Home Assistant not removed again", "share", req.Share, "err", derr)
			}
		}
		undo()
		hass.shares.Kick()
		writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
		return
	}
	// The new password only once the entry is saved: a failed save leaves
	// the entries in Home Assistant working with the old one.
	if !newAccount && !restore && password != "" {
		if _, err := hass.users.SetPassword(setup.Account, password); err != nil {
			writeAccountError(w, err)
			return
		}
	}
	hass.shares.Kick()
	hass.ssh.Kick()
	slog.Info("storage for Home Assistant added", "share", entry.place(), "account", setup.Account, "usage", entry.Usage, "by", currentUser(r).Name, "ip", remoteIP(r))
	res := map[string]any{"setup": setup, "entry": entry}
	if password != "" {
		res["password"] = password
	}
	if req.Register {
		// Home Assistant mounts at once: Samba must know the share, the
		// account and its password first (1.80; before, the first try
		// failed and "enter again" worked).
		hass.haSettle(r.Context())
		// The new password goes to every entry, or the others stop working.
		res["results"] = hass.haRegisterAll(r.Context(), ha, setup, password)
	}
	writeJSON(w, http.StatusCreated, res)
}

// haGrant gives the account access to a share that exists; everyone else
// keeps theirs. Read and write wins over read only.
func (hass haArea) haGrant(share shares.Share, account, access string) error {
	if share.Access[account] == shares.ReadWrite || share.Access[account] == access {
		return nil
	}
	changed := share
	changed.Access = maps.Clone(share.Access)
	if changed.Access == nil {
		changed.Access = map[string]string{}
	}
	changed.Access[account] = access
	return hass.shares.Update(share.Name, changed, hass.storage.Names(), hass.userNames())
}

// haRestoreAccount makes the account of a setup again after it was
// deleted under Settings › Users (owner test of 9 Nov 2026: afterwards no
// storage could be added, every share refused the unknown account). Same
// name, this password, and the access to every entry's share it lost; a
// share that is gone is skipped. Nothing half: on an error it goes again.
func (hass haArea) haRestoreAccount(setup *haStorage, password string) error {
	if _, err := hass.users.Create(setup.Account, password, auth.RoleUser); err != nil {
		return err
	}
	for _, e := range setup.Entries {
		share, found := hass.findShare(e.Share)
		if !found {
			continue
		}
		access := shares.ReadWrite
		if e.ReadOnly {
			access = shares.ReadOnly
		}
		if err := hass.haGrant(share, setup.Account, access); err != nil {
			hass.haDropAccount(setup.Account)
			return err
		}
	}
	slog.Info("account for Home Assistant made again", "account", setup.Account, "entries", len(setup.Entries))
	return nil
}

// haDropAccount takes an account made for Home Assistant away again, with
// its access to the shares.
func (hass haArea) haDropAccount(account string) {
	if err := hass.users.Delete(account); err != nil {
		slog.Warn("account for Home Assistant not removed again", "account", account, "err", err)
	}
	if err := hass.shares.ForgetUser(account); err != nil {
		slog.Warn("access of the account for Home Assistant left in shares", "account", account, "err", err)
	}
}

// handleHAStorageRegister gives the account a new password and enters
// every entry in Home Assistant with it: TitanOS does not keep the old one.
func (hass haArea) handleHAStorageRegister(w http.ResponseWriter, r *http.Request) {
	if !hass.webSession(w, r) {
		return
	}
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return
	}
	edit := &hass.haStoreOf(ha.ID()).edit
	edit.Lock()
	defer edit.Unlock()
	setup, err := hass.haStorage(ha.ID())
	if err != nil || setup == nil || len(setup.Entries) == 0 {
		writeError(w, http.StatusNotFound, "ha_storage_missing", "no storage for Home Assistant is set up")
		return
	}
	if !ha.Active() {
		writeError(w, http.StatusConflict, "ha_not_connected", "Home Assistant is not connected")
		return
	}
	password := haPassword()
	if _, exists := hass.users.Get(setup.Account); !exists {
		if err := hass.haRestoreAccount(setup, password); err != nil {
			writeShareError(w, err)
			return
		}
		hass.ssh.Kick()
	} else if _, err := hass.users.SetPassword(setup.Account, password); err != nil {
		writeAccountError(w, err)
		return
	}
	hass.shares.Kick()
	if server := hass.haServerAddress(r); server != "" && server != setup.Server {
		setup.Server = server
		if err := hass.saveHAStorage(ha.ID(), setup); err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
			return
		}
	}
	hass.haSettle(r.Context())
	results := hass.haRegisterAll(r.Context(), ha, setup, password)
	slog.Info("storage entered in Home Assistant again", "entries", len(setup.Entries), "by", currentUser(r).Name, "ip", remoteIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"setup": setup, "password": password, "results": results})
}

// haSettle waits (at most half a minute) until Samba offers what was just
// changed; if it does not, Home Assistant is asked all the same and its
// answer says what failed.
func (hass haArea) haSettle(ctx context.Context) {
	if hass.shares != nil && !hass.shares.Settle(ctx, 30*time.Second) {
		slog.Warn("Samba not updated in time; entering the storage in Home Assistant all the same")
	}
}

// haRegisterAll enters every entry in Home Assistant with this password:
// new ones are added, those there already get the new password. A failure
// is part of the answer, not an error: the values work by hand as well.
func (hass haArea) haRegisterAll(ctx context.Context, ha *homeassistant.Manager, setup *haStorage, password string) []haResult {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer cancel()
	results := make([]haResult, 0, len(setup.Entries))
	fail := func(reason string) []haResult {
		for _, e := range setup.Entries {
			results = append(results, haResult{Mount: e.Mount, Error: reason})
		}
		return results
	}
	if setup.Server == "" {
		return fail("no address of the NAS that Home Assistant can reach")
	}
	mounts, err := ha.Mounts(ctx)
	if err != nil {
		return fail(haReason(err))
	}
	for _, e := range setup.Entries {
		req := homeassistant.MountRequest{
			Name: e.Mount, Usage: e.Usage, Server: setup.Server, Share: e.place(),
			Username: setup.Account, Password: password, ReadOnly: e.ReadOnly,
		}
		if slices.ContainsFunc(mounts, func(m homeassistant.Mount) bool { return m.Name == e.Mount }) {
			err = ha.UpdateMount(ctx, req)
		} else {
			err = ha.AddMount(ctx, req)
		}
		result := haResult{Mount: e.Mount, OK: err == nil}
		if err != nil {
			result.Error = haReason(err)
		}
		results = append(results, result)
	}
	return results
}

func haReason(err error) string {
	var ce *homeassistant.CommandError
	switch {
	case errors.Is(err, homeassistant.ErrNoSupervisor):
		return "no_supervisor"
	case errors.As(err, &ce) && ce.Message != "":
		return ce.Message
	}
	return err.Error()
}

// With ok it holds the edit lock of the setup; the caller calls the
// returned function when done.
func (hass haArea) haEntry(w http.ResponseWriter, r *http.Request) (*homeassistant.Manager, *haStorage, int, func(), bool) {
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return nil, nil, 0, nil, false
	}
	edit := &hass.haStoreOf(ha.ID()).edit
	edit.Lock()
	setup, err := hass.haStorage(ha.ID())
	if err == nil && setup != nil {
		mount := r.PathValue("mount")
		if i := slices.IndexFunc(setup.Entries, func(e haEntry) bool { return e.Mount == mount }); i >= 0 {
			return ha, setup, i, edit.Unlock, true
		}
	}
	edit.Unlock()
	writeError(w, http.StatusNotFound, "ha_storage_missing", "no such storage for Home Assistant")
	return nil, nil, 0, nil, false
}

func (hass haArea) handleHAStorageChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaxAgeDays int `json:"maxAgeDays"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ha, setup, i, done, ok := hass.haEntry(w, r)
	if !ok {
		return
	}
	defer done()
	if req.MaxAgeDays < 0 || req.MaxAgeDays > 90 || req.MaxAgeDays > 0 && setup.Entries[i].Usage != "backup" {
		writeError(w, http.StatusBadRequest, "ha_storage_max_age", "maxAgeDays is 0 (off) to 90, and only for backups")
		return
	}
	setup.Entries[i].MaxAgeDays = req.MaxAgeDays
	if err := hass.saveHAStorage(ha.ID(), setup); err != nil {
		writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
		return
	}
	hass.handleHAStorage(w, r)
}

// handleHAStorageRemove takes an entry out: of Home Assistant, and the
// account's access to its share unless another entry needs it. Share and
// data stay. Nobody left with access, the person removing it gets it.
func (hass haArea) handleHAStorageRemove(w http.ResponseWriter, r *http.Request) {
	ha, setup, i, done, ok := hass.haEntry(w, r)
	if !ok {
		return
	}
	defer done()
	entry := setup.Entries[i]
	noteTarget(r, entry.place())
	setup.Entries = slices.Delete(setup.Entries, i, i+1)
	if !slices.ContainsFunc(setup.Entries, func(e haEntry) bool { return e.Share == entry.Share }) {
		if share, found := hass.findShare(entry.Share); found && share.Access[setup.Account] != "" {
			changed := share
			changed.Access = maps.Clone(share.Access)
			delete(changed.Access, setup.Account)
			if len(changed.Access) == 0 && !changed.Guest {
				changed.Access[currentUser(r).Name] = shares.ReadWrite
			}
			if err := hass.shares.Update(share.Name, changed, hass.storage.Names(), hass.userNames()); err != nil {
				writeShareError(w, err)
				return
			}
			hass.shares.Kick()
		}
	}
	if err := hass.saveHAStorage(ha.ID(), setup); err != nil {
		writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
		return
	}
	removed := ""
	if ha.Active() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		if err := ha.RemoveMount(ctx, entry.Mount); err != nil {
			removed = haReason(err)
		}
		cancel()
	}
	slog.Info("storage for Home Assistant removed", "share", entry.place(), "haError", removed, "by", currentUser(r).Name, "ip", remoteIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"removedError": removed})
}

// handleHAStorageCheck looks at the backups of Home Assistant right away.
func (hass haArea) handleHAStorageCheck(w http.ResponseWriter, r *http.Request) {
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return
	}
	setup, err := hass.haStorage(ha.ID())
	if err != nil || setup == nil {
		writeError(w, http.StatusNotFound, "ha_storage_missing", "no storage for Home Assistant is set up")
		return
	}
	hass.checkHABackups(r.Context(), ha, setup, time.Now(), true)
	hass.handleHAStorage(w, r)
}

// RunHAStorage looks once a day (and ten minutes after the start) whether
// Home Assistant still puts its backups on the shares. It asks Home
// Assistant, not the disks: a sleeping disk stays asleep.
func (hass haArea) RunHAStorage(ctx context.Context) {
	timer := time.NewTimer(10 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-hass.first.check:
			timer.Reset(time.Minute)
			continue
		}
		if hub := hass.hub(); hub != nil {
			for _, ha := range hub.All() {
				if setup, err := hass.haStorage(ha.ID()); err == nil && setup != nil {
					hass.checkHABackups(ctx, ha, setup, time.Now(), false)
				}
			}
		}
		timer.Reset(24 * time.Hour)
	}
}

// checkHABackups asks once for all backup entries; all says to look also
// at those whose watching is off (a person asked).
func (hass haArea) checkHABackups(ctx context.Context, ha *homeassistant.Manager, setup *haStorage, now time.Time, all bool) {
	var watched []haEntry
	for _, e := range setup.Entries {
		if e.Usage == "backup" && (all || e.MaxAgeDays > 0) {
			watched = append(watched, e)
		}
	}
	if len(watched) == 0 || ha == nil || !ha.Active() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	backups, err := ha.Backups(ctx)
	st := hass.haStoreOf(ha.ID())
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.backups == nil {
		st.backups = map[string]*haBackupState{}
	}
	for _, e := range watched {
		b := st.backups[e.Mount]
		if b == nil {
			b = &haBackupState{}
			st.backups[e.Mount] = b
		}
		b.Checked, b.Error = now, ""
		if err != nil {
			// Unknown is no alarm: an older Home Assistant has no backup/info.
			b.Error = err.Error()
			continue
		}
		latest, found := homeassistant.LatestOn(backups, homeassistant.MountAgent(e.Mount))
		b.Latest, b.Name = time.Time{}, ""
		since := e.Created
		if found {
			b.Latest, b.Name, since = latest.Date, latest.Name, latest.Date
		}
		b.Overdue = e.MaxAgeDays > 0 && now.Sub(since) > time.Duration(e.MaxAgeDays)*24*time.Hour
		switch {
		case b.Overdue && !b.notified:
			b.notified = true
			if hass.notify != nil {
				subject := e.place()
				if label := haLabel(ha); label != "" {
					subject += " (" + label + ")"
				}
				hass.notify.Notify("warning", "backup_ha_overdue", subject)
			}
		case !b.Overdue:
			b.notified = false
		}
	}
}

// haServerAddress is the address of the NAS that Home Assistant reaches:
// the one this NAS uses towards it, else the one the browser used.
func (hass haArea) haServerAddress(r *http.Request) string {
	if ha := hass.haOf(r); ha != nil {
		if settings, _ := ha.Settings(); settings.URL != "" {
			if u, err := url.Parse(settings.URL); err == nil && u.Hostname() != "" {
				port := u.Port()
				if port == "" {
					port = "443"
				}
				if conn, err := net.DialTimeout("udp", net.JoinHostPort(u.Hostname(), port), time.Second); err == nil {
					addr := conn.LocalAddr().(*net.UDPAddr).IP
					conn.Close()
					if !addr.IsLoopback() {
						return addr.String()
					}
				}
			}
		}
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return host
}

// haFolder cleans a folder given relative to the share: no way out of it,
// no hidden or internal folders.
func haFolder(folder string) (string, bool) {
	folder = strings.Trim(strings.ReplaceAll(folder, "\\", "/"), "/")
	if folder == "" {
		return "", true
	}
	if len(folder) > 512 || !fs.ValidPath(folder) {
		return "", false
	}
	for _, part := range strings.Split(folder, "/") {
		if strings.HasPrefix(part, ".") || strings.ContainsAny(part, "\x00\n\r") {
			return "", false
		}
	}
	return folder, true
}

// haFolderExists checks within the share, following no links.
func (hass haArea) haFolderExists(share shares.Share, folder string) bool {
	root, err := os.OpenRoot(hass.shares.Path(share))
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := root.Lstat(folder)
	return err == nil && info.IsDir()
}

// haPassword is the password of the account Home Assistant mounts with.
func haPassword() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// haQuota is the share limit of a new Home Assistant share: the bytes when
// given, otherwise the GiB of older clients; 0 is no limit.
func haQuota(bytes, gib uint64) uint64 {
	if bytes > 0 {
		return bytes
	}
	return gib << 30
}
