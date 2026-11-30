package notes

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

// 1.62 (PLAN §147, owner: "Sperrung der Notizen … per PIN, Passwort,
// Passkey … wie bei Apple Notizen"): a locked note is encrypted in the
// browser (WebCrypto). The NAS keeps only:
//
//   - the text as an envelope "titanos-locked-note:v1\n{v,iv,ct}" (AES-GCM
//     with the account's note key; the plain title beside it in the index,
//     the owner's decision "Titel bleibt sichtbar"),
//   - its attachments encrypted (Encrypted, always a download),
//   - <account>/lock.json: the note key wrapped once per way to unlock
//     (Notiz-PIN, Kontopasswort, Passkey via PRF, Wiederherstellungsschlüssel)
//     – a file of its own, so that an older version that rewrites
//     index.json never drops it.
//
// The NAS never sees a PIN, a password or the note key. It refuses plain
// text for a locked note (also from the Agent), keeps no versions of it,
// does not search, tag or link its text and shows it to nobody but its
// owner.

// LockedPrefix starts the text of a locked note.
const LockedPrefix = "titanos-locked-note:v1\n"

const (
	lockFile     = "lock.json"
	maxLockBytes = 64 << 10
)

// ErrLocked: the note is locked; only its owner changes it, with the
// encrypted text (409).
var ErrLocked = errors.New("notes: the note is locked")

// IsEnvelope reports whether a text is the envelope of a locked note.
func IsEnvelope(text string) bool {
	rest, ok := strings.CutPrefix(text, LockedPrefix)
	if !ok || len(rest) > MaxNoteBytes {
		return false
	}
	var e struct {
		V   int    `json:"v"`
		Kid string `json:"kid"`
		IV  string `json:"iv"`
		CT  string `json:"ct"`
	}
	if json.Unmarshal([]byte(rest), &e) != nil || e.V != 1 || !kidRE.MatchString(e.Kid) {
		return false
	}
	iv, err1 := base64.StdEncoding.DecodeString(e.IV)
	_, err2 := base64.StdEncoding.DecodeString(e.CT)
	return err1 == nil && err2 == nil && len(iv) == 12 && len(e.CT) >= 24
}

var kidRE = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{8,32}$`)

// envelopeKid is the key id an envelope names ("" when it is none).
func envelopeKid(text string) string {
	rest, ok := strings.CutPrefix(text, LockedPrefix)
	if !ok {
		return ""
	}
	var e struct {
		Kid string `json:"kid"`
	}
	_ = json.Unmarshal([]byte(rest), &e)
	return e.Kid
}

// keyringKid is the key id of a keyring ("" when it is none).
func keyringKid(ring string) string {
	var r struct {
		Kid string `json:"kid"`
	}
	if json.Unmarshal([]byte(ring), &r) != nil || !kidRE.MatchString(r.Kid) {
		return ""
	}
	return r.Kid
}

// cleanTitle is the plain title the browser sends for a locked note.
func cleanTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	return limitRunes(title, 200)
}

// Keyring returns the account's lock.json ("" when it has none).
func (s *Store) Keyring(viewer string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return "", err
	}
	defer root.Close()
	acc, err := s.accountLocked(root, viewer)
	if err != nil {
		return "", err
	}
	if acc.stale {
		return "", nil
	}
	data, err := root.ReadFile(acc.name + "/" + lockFile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	return string(data), nil
}

// SetKeyring writes the account's lock.json: a JSON object the browser
// made (wrapped keys, salts, no secret in plain); "" is refused while a
// note of the account is locked.
func (s *Store) SetKeyring(viewer, keyring string) error {
	if len(keyring) > maxLockBytes {
		return ErrTooBig
	}
	var obj map[string]any
	if json.Unmarshal([]byte(keyring), &obj) != nil || obj == nil {
		return ErrInvalid
	}
	kid := keyringKid(keyring)
	if kid == "" {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return err
	}
	defer root.Close()
	acc, err := s.accountLocked(root, viewer)
	if err != nil {
		return err
	}
	if acc.stale || !dirExists(root, acc.name) {
		if err := s.saveLocked(root, acc); err != nil {
			return err
		}
	}
	// The note key of an account is pinned once it is set: a second setup
	// (another device at the same time) never replaces it, else the notes
	// locked with the first one could not be opened any more.
	if old, err := root.ReadFile(acc.name + "/" + lockFile); err == nil {
		if k := keyringKid(string(old)); k != "" && k != kid {
			return ErrConflict
		}
	}
	return writeFile(root, acc, "", lockFile, []byte(keyring))
}

// keyKidLocked is the key id of the account's keyring ("" without one).
func (s *Store) keyKidLocked(root *os.Root, acc *account) string {
	data, err := root.ReadFile(acc.name + "/" + lockFile)
	if err != nil {
		return ""
	}
	return keyringKid(string(data))
}

// Pepper is a secret of this NAS (in /config, never on the volume) mixed
// into the PIN and the password of an account's lock: a copy of the volume
// or of a backup alone is not enough to try PINs.
// Without create, "" while there is none yet (a read never writes /config).
func (a *App) Pepper(account string, create bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.load()
	if a.state.LockSecret == "" && !create {
		return "", nil
	}
	if a.state.LockSecret == "" {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		next := a.state
		next.LockSecret = base64.StdEncoding.EncodeToString(b[:])
		if a.Config != nil {
			if err := a.Config.WriteJSON(appFile, next); err != nil {
				return "", err
			}
		}
		a.state = next
	}
	m := hmac.New(sha256.New, []byte(a.state.LockSecret))
	m.Write([]byte("titanos-notes-lock\x00" + account))
	return base64.StdEncoding.EncodeToString(m.Sum(nil)), nil
}
