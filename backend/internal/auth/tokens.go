package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

const tokenFile = "users/api-tokens.json"

// TokenScopes are the scopes a token can have. system:write lets MCP
// manage the NAS (storage, shares, backups, accounts, plugins, firewall,
// updates, power, Home Assistant); older versions ignore it. pim:read and
// pim:write (1.93) open the calendar, contact, reminder, mail and note tools
// of the account over MCP, below the Kyce rights of the account; they open
// no REST route.
var TokenScopes = []string{"system:read", "system:write", "files:read", "files:write", "docker:read", "docker:write", "vms:read", "vms:write", "pim:read", "pim:write", "mcp"}

// AdminScope reports whether only owners and administrators may hold a scope.
func AdminScope(scope string) bool {
	return scope == "system:write" || strings.HasPrefix(scope, "docker:") || strings.HasPrefix(scope, "vms:")
}

var ErrInvalidToken = errors.New("invalid token name, scopes or token limit")

type APIToken struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	User           string    `json:"user"`
	AccountCreated time.Time `json:"accountCreated"`
	AccountKey     string    `json:"accountKey,omitempty"`
	Scopes         []string  `json:"scopes"`
	Created        time.Time `json:"created"`
	// MCPOnly: the token works only at the MCP server, never on the REST
	// API (1.80: the token of an account's Nod).
	MCPOnly bool `json:"mcpOnly,omitempty"`
	// Agent names the agent the token belongs to (1.98: "nod", the token of
	// an account's Nod): MCP then offers the agent's tools under its own
	// rights (docs/NOD.md). Older titand ignore the field.
	Agent    string    `json:"agent,omitempty"`
	LastUsed time.Time `json:"lastUsed,omitempty"`
	Hash     string    `json:"hash,omitempty"`
}

// Tokens are loaded once; use never writes to or polls the boot stick.
type Tokens struct {
	mu     sync.Mutex
	store  *config.Store
	tokens []APIToken
	loaded bool
}

func NewTokens(store *config.Store) *Tokens {
	t := &Tokens{store: store}
	t.mu.Lock()
	t.loadLocked()
	t.mu.Unlock()
	return t
}

// loadLocked reads the tokens until that worked once. A missing file means "no tokens" only when the stick is there
// (its users folder can be listed): a stick that was not mounted yet at
// start must not lead to a new, empty file that revokes every token.
func (t *Tokens) loadLocked() {
	if t.loaded || t.store == nil {
		return
	}
	var tokens []APIToken
	err := t.store.ReadJSON(tokenFile, &tokens)
	if errors.Is(err, fs.ErrNotExist) {
		if names, listErr := t.store.List("users"); listErr == nil && names != nil {
			err = nil
		}
	}
	if err == nil {
		t.tokens, t.loaded = tokens, true
	}
}

// ofAccount reports whether token belongs to user as the account is now:
// a token of a deleted account of the same name, or from before a password
// change, no longer counts (it cannot sign in either, tokenAccount).
func (token APIToken) ofAccount(user User) bool {
	return token.User == user.Name && token.AccountCreated.Equal(user.Created) && token.AccountKey == TokenAccountKey(user)
}

// List returns the tokens of user that are still valid.
func (t *Tokens) List(user User) []APIToken {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	list := []APIToken{}
	for _, token := range t.tokens {
		if token.ofAccount(user) {
			token.Hash = ""
			token.AccountKey = ""
			token.Scopes = slices.Clone(token.Scopes)
			list = append(list, token)
		}
	}
	return list
}

func (t *Tokens) Create(user User, name string, scopes []string) (APIToken, string, error) {
	return t.create(user, name, scopes, false, "")
}

// CreateMCPOnly makes a token that works only at the MCP server.
func (t *Tokens) CreateMCPOnly(user User, name string, scopes []string) (APIToken, string, error) {
	return t.create(user, name, scopes, true, "")
}

// CreateAgent makes the MCP-only token of an agent of the account (1.98:
// "nod"); the scopes follow the agent's rights (SetScopes).
func (t *Tokens) CreateAgent(user User, name, agent string, scopes []string) (APIToken, string, error) {
	return t.create(user, name, scopes, true, agent)
}

// SetScopes changes the scopes of an agent's token when its rights change.
// The stick is written only when they differ.
func (t *Tokens) SetScopes(user User, id string, scopes []string) error {
	scopes = slices.Compact(slices.Sorted(slices.Values(scopes)))
	for _, scope := range scopes {
		if !slices.Contains(TokenScopes, scope) || (!user.Role.CanAdminister() && AdminScope(scope)) {
			return ErrInvalidToken
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	if !t.loaded {
		return ErrNotLoaded
	}
	i := slices.IndexFunc(t.tokens, func(token APIToken) bool { return token.ID == id && token.ofAccount(user) })
	if i < 0 {
		return ErrNotFound
	}
	if t.tokens[i].Agent == "" {
		return ErrInvalidToken
	}
	if slices.Equal(t.tokens[i].Scopes, scopes) {
		return nil
	}
	next := slices.Clone(t.tokens)
	next[i].Scopes = scopes
	if err := t.store.WriteJSON(tokenFile, next); err != nil {
		return err
	}
	t.tokens = next
	return nil
}

func (t *Tokens) create(user User, name string, scopes []string, mcpOnly bool, agent string) (APIToken, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	if !t.loaded {
		return APIToken{}, "", ErrNotLoaded
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "\r\n\x00") {
		return APIToken{}, "", ErrInvalidToken
	}
	if len(scopes) == 0 {
		scopes = []string{"system:read"}
	}
	scopes = slices.Compact(slices.Sorted(slices.Values(scopes)))
	for _, scope := range scopes {
		if !slices.Contains(TokenScopes, scope) || (!user.Role.CanAdminister() && AdminScope(scope)) {
			return APIToken{}, "", ErrInvalidToken
		}
	}
	count := 0
	for _, token := range t.tokens {
		if token.ofAccount(user) {
			count++
		}
	}
	if count >= 32 {
		return APIToken{}, "", ErrInvalidToken
	}
	idBytes := make([]byte, 12)
	secret := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return APIToken{}, "", err
	}
	if _, err := rand.Read(secret); err != nil {
		return APIToken{}, "", err
	}
	id := hex.EncodeToString(idBytes)
	plain := "titanos_" + id + "_" + base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(plain))
	token := APIToken{ID: id, Name: name, User: user.Name, AccountCreated: user.Created, AccountKey: TokenAccountKey(user), Scopes: scopes, Created: time.Now().UTC(), MCPOnly: mcpOnly, Agent: agent, Hash: hex.EncodeToString(hash[:])}
	// Left-overs of an earlier account of this name go with this write.
	next := slices.DeleteFunc(slices.Clone(t.tokens), func(old APIToken) bool { return old.User == user.Name && !old.ofAccount(user) })
	next = append(next, token)
	if err := t.store.WriteJSON(tokenFile, next); err != nil {
		return APIToken{}, "", err
	}
	t.tokens = next
	token.Hash = ""
	token.AccountKey = ""
	return token, plain, nil
}

// Password changes and delete/recreate invalidate tokens even when account
// creation timestamps have the same one-second resolution.
func TokenAccountKey(user User) string {
	h := sha256.Sum256([]byte(user.PasswordHash))
	return hex.EncodeToString(h[:])
}

func (t *Tokens) Lookup(plain string) (APIToken, bool) {
	if len(plain) > 128 {
		return APIToken{}, false
	}
	parts := strings.SplitN(plain, "_", 3)
	if len(parts) != 3 || parts[0] != "titanos" {
		return APIToken{}, false
	}
	hash := sha256.Sum256([]byte(plain))
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	if !t.loaded {
		return APIToken{}, false
	}
	for i := range t.tokens {
		token := &t.tokens[i]
		if token.ID != parts[1] {
			continue
		}
		expected, err := hex.DecodeString(token.Hash)
		if err != nil || subtle.ConstantTimeCompare(hash[:], expected) != 1 {
			return APIToken{}, false
		}
		token.LastUsed = time.Now().UTC()
		copy := *token
		copy.Hash = ""
		copy.Scopes = slices.Clone(copy.Scopes)
		return copy, true
	}
	return APIToken{}, false
}

func (t *Tokens) Revoke(user, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	if !t.loaded {
		return ErrNotLoaded
	}
	next := slices.DeleteFunc(slices.Clone(t.tokens), func(token APIToken) bool { return token.User == user && token.ID == id })
	if len(next) == len(t.tokens) {
		return ErrNotFound
	}
	if err := t.store.WriteJSON(tokenFile, next); err != nil {
		return err
	}
	t.tokens = next
	return nil
}

// RemoveUser deletes the tokens of a deleted account, so that a new account
// of the same name does not see them. The stick is written only if there
// were any.
func (t *Tokens) RemoveUser(name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	if !t.loaded {
		return ErrNotLoaded
	}
	next := slices.DeleteFunc(slices.Clone(t.tokens), func(token APIToken) bool { return token.User == name })
	if len(next) == len(t.tokens) {
		return nil
	}
	if err := t.store.WriteJSON(tokenFile, next); err != nil {
		return err
	}
	t.tokens = next
	return nil
}
