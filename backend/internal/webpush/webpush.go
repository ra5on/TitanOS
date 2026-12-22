// Package webpush sends TitanOS notifications to browsers and to web apps on
// the home screen (Safari on iOS from 16.4, Chrome, Firefox, Edge) over the
// Web Push protocol: RFC 8030 for delivery, RFC 8291 for the encryption of
// the message and RFC 8292 (VAPID) to name the sender. Standard library
// only.
//
// A browser subscribes with the public VAPID key of this NAS and hands over
// an endpoint at its push service plus two keys. titand keeps the
// subscriptions and its key in /config/notify/webpush.json (written only
// when a device is added or removed) and posts encrypted messages to the
// endpoints. Endpoints must be HTTPS at a known push service: the address
// comes from a browser and must never make the NAS post somewhere else.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

const (
	file = "notify/webpush.json"
	// At most this many devices per account and in all.
	maxPerUser = 20
	maxDevices = 100
	// contact is the "sub" of the VAPID token: who runs the sender.
	contact = "https://github.com/ra5on/TitanOS"
)

var (
	ErrInvalid  = errors.New("webpush: invalid subscription")
	ErrNotFound = errors.New("webpush: no such device")
	ErrTooMany  = errors.New("webpush: too many devices")
	// ErrGone means the push service no longer knows the subscription.
	ErrGone = errors.New("webpush: subscription expired")
	b64     = base64.RawURLEncoding
	// pushHosts are the push services of the browsers; an endpoint must be
	// one of them or a name under one of them.
	pushHosts = []string{"push.apple.com", "fcm.googleapis.com", "push.services.mozilla.com", "notify.windows.com"}
)

// Subscription is what PushManager.subscribe() hands out (toJSON()).
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// Device is a subscribed browser as the web UI sees it, without its keys.
type Device struct {
	ID      string    `json:"id"`
	User    string    `json:"user"`
	Name    string    `json:"name"`
	Service string    `json:"service"`
	Created time.Time `json:"created"`
	// Off are the kinds of messages this device does not want (PLAN 59,
	// 82-3): KindNAS (what the bell shows), KindAgent (the KI-Agent's) and
	// KindCamera (the cameras'). Empty, as in older files, means all.
	Off          []string `json:"off,omitempty"`
	PriorityOnly bool     `json:"priorityOnly,omitempty"`
	// App is the app the device subscribed in (1.07): AppTitanOS or
	// AppAgent. On the iPhone every web app on the home screen is a
	// container of its own with its own subscription; a message opens the
	// app that got it. Empty, as in older files, is TitanOS.
	App string `json:"app,omitempty"`
	// OffGroups (1.79) are the groups of TitanOS messages (notify.Groups:
	// backup, disks, apps, power, updates, security, usb, other) this
	// device does not want while it wants KindNAS. Older versions drop the
	// field when they save; the device then gets every group again.
	OffGroups []string `json:"offGroups,omitempty"`
}

// Apps a device can belong to.
const (
	AppTitanOS = "titanos"
	AppAgent   = "agent"
)

// app is the device's app, TitanOS for devices of older files.
func (d Device) app() string {
	if d.App == AppAgent {
		return AppAgent
	}
	return AppTitanOS
}

// Kinds of messages a device can switch off.
const (
	KindNAS   = "nas"
	KindAgent = "agent"
	// KindCamera are the messages of the NVR's cameras to the accounts a
	// camera names (SendCamera); separate from KindAgent, so that the
	// agent's switch never silences a camera.
	KindCamera = "camera"
	// KindMail is new mail in T-Mail (SendMail, docs/TMAIL.md), to the
	// account whose mailbox it is.
	KindMail = "mail"
)

// kinds are all kinds, in the order Off lists them.
var kinds = []string{KindNAS, KindAgent, KindCamera, KindMail}

func (d Device) wants(kind string) bool { return !slices.Contains(d.Off, kind) }

// SetKinds switches the kinds of messages of a device of user: want names
// a kind and whether the device gets it; kinds left out stay as they are
// (a page of an older version knows only nas and agent).
func (m *Manager) SetKinds(user, id string, want map[string]bool) (Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Devices, func(d stored) bool { return d.ID == id && d.User == user })
	if i < 0 {
		return Device{}, ErrNotFound
	}
	var off []string
	for _, kind := range kinds {
		on, given := want[kind]
		if !given {
			on = m.st.Devices[i].wants(kind)
		}
		if !on {
			off = append(off, kind)
		}
	}
	next := m.st
	next.Devices = slices.Clone(m.st.Devices)
	next.Devices[i].Off = off
	if only, ok := want["priorityOnly"]; ok {
		next.Devices[i].PriorityOnly = only
	}
	if err := m.store.WriteJSON(file, next); err != nil {
		return Device{}, err
	}
	m.st = next
	return next.Devices[i].Device, nil
}

// SetGroups switches single groups of TitanOS messages of a device of
// user (1.79): want names a group and whether the device gets it; groups
// left out stay as they are. Unknown groups are refused.
func (m *Manager) SetGroups(user, id string, want map[string]bool, known []string) (Device, error) {
	for g := range want {
		if !slices.Contains(known, g) {
			return Device{}, ErrUnknownGroup
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Devices, func(d stored) bool { return d.ID == id && d.User == user })
	if i < 0 {
		return Device{}, ErrNotFound
	}
	var off []string
	for _, g := range known {
		on, given := want[g]
		if !given {
			on = !slices.Contains(m.st.Devices[i].OffGroups, g)
		}
		if !on {
			off = append(off, g)
		}
	}
	next := m.st
	next.Devices = slices.Clone(m.st.Devices)
	next.Devices[i].OffGroups = off
	if err := m.store.WriteJSON(file, next); err != nil {
		return Device{}, err
	}
	m.st = next
	return next.Devices[i].Device, nil
}

// ErrUnknownGroup is a group of messages TitanOS does not know.
var ErrUnknownGroup = errors.New("unknown group of messages")

type stored struct {
	Device
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

type state struct {
	// Key is the VAPID key of this NAS (PKCS #8, base64).
	Key     string   `json:"key"`
	Devices []stored `json:"devices"`
}

// Message is what the service worker shows.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Tag replaces an older notification with the same tag.
	Tag string `json:"tag,omitempty"`
	URL string `json:"url,omitempty"`
	// Urgent asks the push service to deliver at once (errors).
	Urgent bool `json:"-"`
	// Severity of a NAS message (info, warning, error) for the paired
	// apps (Mirror); not sent to browsers.
	Severity string `json:"-"`
	Badge    *int   `json:"badge,omitempty"`
	// Group of a TitanOS message (notify.GroupOf, 1.79); not sent to
	// browsers. Empty: every device that wants KindNAS gets it.
	Group    string       `json:"-"`
	Approval bool         `json:"-"`
	Test     *TestReceipt `json:"test,omitempty"`
}

type BadgeFunc func(user string) *int

func (m *Manager) SetBadge(f BadgeFunc) { m.badge.Store(&f) }

type TestReceipt struct {
	Device string    `json:"device"`
	User   string    `json:"user"`
	Sent   time.Time `json:"sent"`
}

// MirrorFunc gets every message as it is sent, also when the account has
// no subscribed browser: user "" for Broadcast (every owner and
// administrator), else the account; kind is KindNAS, KindAgent,
// KindCamera or KindMail. It must not block.
type MirrorFunc func(user, kind string, msg Message)

// Manager keeps the subscriptions and sends.
type Manager struct {
	store *config.Store
	// Allowed tells whether an account may still get notifications (owner
	// or administrator, not locked); nil allows all.
	Allowed func(user string) bool
	// Personal tells whether an account may get its own messages (SendTo,
	// e.g. the KI-Agent's, PLAN 58); nil falls back to Allowed. Accounts
	// with the role "Benutzer" get these but no notifications of the NAS.
	Personal func(user string) bool
	client   *http.Client
	now      func() time.Time
	// checkHost decides which endpoint hosts are taken; tests replace it.
	checkHost func(hostport string) bool

	// mirror hands every message to the paired Android apps (appnotify).
	mirror atomic.Pointer[MirrorFunc]
	badge  atomic.Pointer[BadgeFunc]

	mu     sync.Mutex
	loaded bool
	key    *ecdsa.PrivateKey
	st     state
}

// New returns a manager for the configuration in store.
func New(store *config.Store) *Manager {
	return &Manager{store: store, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		now: time.Now, checkHost: knownHost}
}

// knownHost takes the host (with port, if any) of an endpoint.
func knownHost(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, ""
	}
	if port != "" && port != "443" {
		return false
	}
	host = strings.ToLower(host)
	return slices.ContainsFunc(pushHosts, func(h string) bool { return host == h || strings.HasSuffix(host, "."+h) })
}

// Load reads key and devices from /config.
func (m *Manager) Load() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var st state
	if err := m.store.ReadJSON(file, &st); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if st.Key != "" {
		der, err := base64.StdEncoding.DecodeString(st.Key)
		if err != nil {
			return fmt.Errorf("webpush key: %w", err)
		}
		parsed, err := x509.ParsePKCS8PrivateKey(der)
		key, ok := parsed.(*ecdsa.PrivateKey)
		if err != nil || !ok || key.Curve != elliptic.P256() {
			return errors.New("webpush key is not a P-256 key")
		}
		m.key = key
	}
	m.st, m.loaded = st, true
	return nil
}

// ensureKey makes the VAPID key on first use; called with mu held.
func (m *Manager) ensureKey() error {
	if m.key != nil {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	next := m.st
	next.Key = base64.StdEncoding.EncodeToString(der)
	if err := m.store.WriteJSON(file, next); err != nil {
		return err
	}
	m.key, m.st = key, next
	return nil
}

func publicBytes(key *ecdsa.PrivateKey) []byte {
	pub, _ := key.PublicKey.ECDH()
	return pub.Bytes()
}

// PublicKey is the VAPID key browsers subscribe with (applicationServerKey).
func (m *Manager) PublicKey() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return "", errors.New("webpush: not loaded")
	}
	if err := m.ensureKey(); err != nil {
		return "", err
	}
	return b64.EncodeToString(publicBytes(m.key)), nil
}

// check validates a subscription and returns its decoded keys.
func (m *Manager) check(s Subscription) (*url.URL, []byte, []byte, error) {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || len(s.Endpoint) > 1024 || !m.checkHost(u.Host) {
		return nil, nil, nil, fmt.Errorf("%w: endpoint", ErrInvalid)
	}
	pub, err := b64.DecodeString(strings.TrimRight(s.Keys.P256dh, "="))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: p256dh", ErrInvalid)
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return nil, nil, nil, fmt.Errorf("%w: p256dh", ErrInvalid)
	}
	auth, err := b64.DecodeString(strings.TrimRight(s.Keys.Auth, "="))
	if err != nil || len(auth) != 16 {
		return nil, nil, nil, fmt.Errorf("%w: auth", ErrInvalid)
	}
	return u, pub, auth, nil
}

func deviceID(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:8])
}

// Subscribe adds or renews a device of user in the TitanOS app.
func (m *Manager) Subscribe(user, name string, s Subscription) (Device, error) {
	return m.SubscribeApp(user, name, AppTitanOS, s)
}

// SubscribeApp adds or renews a device of user in an app (AppTitanOS or
// AppAgent; anything else is TitanOS).
func (m *Manager) SubscribeApp(user, name, app string, s Subscription) (Device, error) {
	if app != AppAgent {
		app = AppTitanOS
	}
	u, pub, auth, err := m.check(s)
	if err != nil {
		return Device{}, err
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 60 || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return Device{}, fmt.Errorf("%w: name", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return Device{}, errors.New("webpush: not loaded")
	}
	if err := m.ensureKey(); err != nil {
		return Device{}, err
	}
	id := deviceID(s.Endpoint)
	devices := slices.DeleteFunc(slices.Clone(m.st.Devices), func(d stored) bool { return d.ID == id })
	mine := 0
	for _, d := range devices {
		if d.User == user {
			mine++
		}
	}
	if mine >= maxPerUser || len(devices) >= maxDevices {
		return Device{}, ErrTooMany
	}
	d := stored{Device: Device{ID: id, User: user, Name: name, Service: u.Hostname(), Created: m.now().UTC(), App: app},
		Endpoint: s.Endpoint, P256dh: b64.EncodeToString(pub), Auth: b64.EncodeToString(auth)}
	for _, existing := range m.st.Devices {
		if existing.ID == id && existing.User == user {
			d.Off = slices.Clone(existing.Off)
			d.PriorityOnly = existing.PriorityOnly
			d.Created = existing.Created
			break
		}
	}
	next := m.st
	next.Devices = append(devices, d)
	if err := m.store.WriteJSON(file, next); err != nil {
		return Device{}, err
	}
	m.st = next
	return d.Device, nil
}

// Devices lists the devices of user.
func (m *Manager) Devices(user string) []Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Device{}
	for _, d := range m.st.Devices {
		if d.User == user {
			d.App = d.app()
			out = append(out, d.Device)
		}
	}
	return out
}

// pick chooses the devices of one account a message goes to (1.07): those
// of the app the message belongs to (the KI-Agent's chats to the agent
// app, everything else to TitanOS) that want its kind; when the account
// has none there, those of the other app, so that nothing is lost.
func pick(devices []stored, user, app, kind string, msg Message) []stored {
	var own, other []stored
	for _, d := range devices {
		if d.User != user || !d.wants(kind) || (d.PriorityOnly && !msg.Approval && msg.Severity != "error") ||
			kind == KindNAS && msg.Group != "" && slices.Contains(d.OffGroups, msg.Group) {
			continue
		}
		if d.app() == app {
			own = append(own, d)
		} else {
			other = append(other, d)
		}
	}
	if len(own) > 0 {
		return own
	}
	return other
}

// AppOf is the app a message belongs to: the KI-Agent's messages about a
// chat (tag "agent-<chat>") and, since 1.39, those of the personal Agent
// about a job (tag "personal-agent-<job>") to the agent app, all others to
// TitanOS. Before 1.39 the personal Agent's messages counted as TitanOS:
// with any TitanOS browser subscribed, the Agent app on the home screen of
// the iPhone never got them.
//
// 1.83 (AP J): every tag of the personal Agent ("personal-…": also
// "personal-task-<id>" of a run that failed and "personal-approvals-<run>"
// of a bundle of approvals) belongs to the agent app; before, those two
// went to TitanOS whenever the account had a TitanOS browser.
func AppOf(msg Message) string {
	if strings.HasPrefix(msg.Tag, "agent-") || strings.HasPrefix(msg.Tag, "personal-") {
		return AppAgent
	}
	return AppTitanOS
}

// CameraDevices counts the devices of user that take camera messages and
// those that switched them off (the camera form says why a push would not
// arrive).
func (m *Manager) CameraDevices(user string) (on, off int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.st.Devices {
		switch {
		case d.User != user:
		case d.wants(KindCamera) && !d.PriorityOnly:
			on++
		default:
			off++
		}
	}
	return on, off
}

// Remove takes a device of user away.
func (m *Manager) Remove(user, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.removeLocked(func(d stored) bool { return d.ID == id && d.User == user })
}

// ForgetUser takes every device of a removed account away, so that a new
// account of the same name does not send its messages to them.
func (m *Manager) ForgetUser(user string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.removeLocked(func(d stored) bool { return d.User == user }); !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

func (m *Manager) removeLocked(match func(stored) bool) error {
	if !slices.ContainsFunc(m.st.Devices, match) {
		return ErrNotFound
	}
	next := m.st
	next.Devices = slices.DeleteFunc(slices.Clone(m.st.Devices), match)
	if err := m.store.WriteJSON(file, next); err != nil {
		return err
	}
	m.st = next
	return nil
}

// Test sends a message to one device of user and waits for the answer.
func (m *Manager) Test(ctx context.Context, user, id string, msg Message) error {
	m.mu.Lock()
	var target *stored
	for _, d := range m.st.Devices {
		if d.ID == id && d.User == user {
			target = &d
			break
		}
	}
	m.mu.Unlock()
	if target == nil {
		return ErrNotFound
	}
	return m.sendTo(ctx, *target, msg)
}

func (m *Manager) personal(user string) bool {
	if m.Personal != nil {
		return m.Personal(user)
	}
	return m.Allowed == nil || m.Allowed(user)
}

// SetMirror sets what gets every message besides the browsers (the
// paired Android apps, appnotify); nil for none.
func (m *Manager) SetMirror(f MirrorFunc) {
	if f == nil {
		m.mirror.Store(nil)
		return
	}
	m.mirror.Store(&f)
}

func (m *Manager) mirrorTo(user, kind string, msg Message) {
	if f := m.mirror.Load(); f != nil {
		(*f)(user, kind, msg)
	}
}

// Broadcast sends a message to every device whose account may still get
// notifications, in the background, one attempt each with one retry.
func (m *Manager) Broadcast(msg Message) {
	m.mirrorTo("", KindNAS, msg)
	m.mu.Lock()
	all := slices.Clone(m.st.Devices)
	m.mu.Unlock()
	var devices []stored
	seen := map[string]bool{}
	for _, d := range all {
		if seen[d.User] || (m.Allowed != nil && !m.Allowed(d.User)) {
			continue
		}
		seen[d.User] = true
		devices = append(devices, pick(all, d.User, AppOf(msg), KindNAS, msg)...)
	}
	for _, d := range devices {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := m.sendTo(ctx, d, msg)
			if err != nil && !errors.Is(err, ErrGone) {
				time.Sleep(10 * time.Second)
				err = m.sendTo(ctx, d, msg)
			}
			if err != nil {
				slog.Warn("web push not delivered", "device", d.ID, "service", d.Service, "err", err)
			}
		}()
	}
}

// SendCamera sends a camera's message to every device of one account
// that did not switch camera messages off (PLAN 82-3), in the background
// like SendTo. The NVR has checked that the account may see the camera; a
// locked or deleted account gets nothing here either (Personal). The
// agent's switch does not count.
func (m *Manager) SendCamera(user string, msg Message) {
	m.send(user, KindCamera, msg, nil)
}

// SendMail sends a message about new mail to every device of one account
// that did not switch mail messages off. T-Mail has checked that the
// account may use it; a locked or deleted account gets nothing here
// either (Personal).
func (m *Manager) SendMail(user string, msg Message) {
	m.send(user, KindMail, msg, nil)
}

// SendTo sends a message to every device of one account, in the
// background, like Broadcast. The KI-Agent uses it for "fertig" and
// "wartet auf dich"; the message only opens the page, it never approves.
func (m *Manager) SendTo(user string, msg Message) {
	m.send(user, KindAgent, msg, nil)
}

// Delivery is what became of one message to the devices of one account
// (1.83, AP J): how many devices it went to, how many push services took
// it, how many no longer knew the subscription (404/410: the device was
// removed) and how many failed otherwise, with the first error.
type Delivery struct {
	Devices   int    `json:"devices"`
	Delivered int    `json:"delivered"`
	Gone      int    `json:"gone,omitempty"`
	Failed    int    `json:"failed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// SendToReport is SendTo that says what became of the message: it returns
// the number of devices the message goes to at once; done (may be nil)
// gets the result in the background once every one of them answered. With
// no device done is never called.
func (m *Manager) SendToReport(user string, msg Message, done func(Delivery)) int {
	return m.send(user, KindAgent, msg, done)
}

// send sends to the devices of one account that want kind.
func (m *Manager) send(user, kind string, msg Message, done func(Delivery)) int {
	if !m.personal(user) {
		return 0
	}
	m.mirrorTo(user, kind, msg)
	m.mu.Lock()
	devices := pick(slices.Clone(m.st.Devices), user, AppOf(msg), kind, msg)
	m.mu.Unlock()
	var (
		mu     sync.Mutex
		result = Delivery{Devices: len(devices)}
		left   = len(devices)
	)
	for _, d := range devices {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := m.sendTo(ctx, d, msg)
			switch {
			case errors.Is(err, ErrGone):
				// 1.83 (AP J): no longer silent; sendTo removed the device.
				slog.Info("web push subscription gone, device removed", "device", d.ID, "service", d.Service)
			case err != nil:
				slog.Warn("web push not delivered", "device", d.ID, "service", d.Service, "err", err)
			}
			mu.Lock()
			switch {
			case err == nil:
				result.Delivered++
			case errors.Is(err, ErrGone):
				result.Gone++
			default:
				result.Failed++
				if result.Error == "" {
					result.Error = err.Error()
				}
			}
			left--
			last, out := left == 0, result
			mu.Unlock()
			if last && done != nil {
				done(out)
			}
		}()
	}
	return len(devices)
}

// sendTo encrypts and posts one message; a subscription the push service
// no longer knows is removed.
func (m *Manager) sendTo(ctx context.Context, d stored, msg Message) error {
	m.mu.Lock()
	key := m.key
	m.mu.Unlock()
	if key == nil {
		return errors.New("webpush: no key")
	}
	u, pub, auth, err := m.check(Subscription{Endpoint: d.Endpoint, Keys: struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	}{d.P256dh, d.Auth}})
	if err != nil {
		return err
	}
	if badge := m.badge.Load(); badge != nil && *badge != nil {
		msg.Badge = (*badge)(d.User)
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	body, err := encrypt(payload, pub, auth)
	if err != nil {
		return err
	}
	token, err := vapidToken(key, u.Scheme+"://"+u.Host, m.now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	urgency := "normal"
	if msg.Urgent {
		urgency = "high"
	}
	req.Header.Set("Urgency", urgency)
	req.Header.Set("Authorization", "vapid t="+token+", k="+b64.EncodeToString(publicBytes(key)))
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("webpush: %s not reachable", u.Hostname())
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		m.mu.Lock()
		_ = m.removeLocked(func(s stored) bool { return s.ID == d.ID }) // cleanup, best effort: nothing more can be done if it fails
		m.mu.Unlock()
		return ErrGone
	case resp.StatusCode >= 300:
		return fmt.Errorf("webpush: %s answered %d %s", u.Hostname(), resp.StatusCode, strings.TrimSpace(string(answer)))
	}
	return nil
}

// encrypt is RFC 8291 with the aes128gcm content coding of RFC 8188, one
// record.
func encrypt(plaintext, uaPublic, authSecret []byte) ([]byte, error) {
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := as.PublicKey().Bytes()
	prkKey, err := hkdf.Extract(sha256.New, shared, authSecret)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(uaPublic)+string(asPublic), 32)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 0, 16+4+1+len(asPublic))
	header = append(header, salt...)
	header = binary.BigEndian.AppendUint32(header, 4096)
	header = append(header, byte(len(asPublic)))
	header = append(header, asPublic...)
	// 0x02 marks the last (and only) record.
	return gcm.Seal(header, nonce, append(slices.Clone(plaintext), 0x02), nil), nil
}

// vapidToken is the signed JWT (ES256) of RFC 8292 for one push service.
func vapidToken(key *ecdsa.PrivateKey, audience string, now time.Time) (string, error) {
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": now.Add(12 * time.Hour).Unix(), "sub": contact})
	if err != nil {
		return "", err
	}
	signing := header + "." + b64.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signing + "." + b64.EncodeToString(sig), nil
}
