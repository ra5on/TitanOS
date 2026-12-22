// Package notify tells people what happens on the NAS: in the web UI and,
// where set up, by e-mail and push message (ntfy, Telegram, Discord).
//
// Messages are kept in memory for the web UI. Where they are sent to is
// stored in /config/notify/settings.json; passwords and tokens in it never
// leave the NAS through the API.
package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/httpfetch"
	"github.com/ra5on/TitanOS/backend/internal/netguard"
)

const (
	settingsFile = "notify/settings.json"
	// keep is how many messages the web UI can look back on.
	keep = 100
)

var (
	// ErrInvalid means a setting is not acceptable; the message says which.
	ErrInvalid = errors.New("notify: invalid setting")
	// ErrNotLoaded means /config could not be read, so nothing is written
	// to it either: that would replace what is stored there.
	ErrNotLoaded = errors.New("notify: settings not loaded from /config")
)

// Severities of a message.
const (
	Info    = "info"
	Warning = "warning"
	Error   = "error"
)

// Message is something worth telling.
type Message struct {
	ID   int       `json:"id"`
	Time time.Time `json:"time"`
	// Severity is info, warning or error.
	Severity string `json:"severity"`
	// Kind names the event (volume_degraded, …); Subject what it is about.
	// The web UI makes its own text from them, in the viewer's language.
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	// Title and Text are the message in the language of the settings, as
	// it is sent out.
	Title string `json:"title"`
	Text  string `json:"text"`
	// To are the accounts whose bell shows the message (the recipients a
	// camera names, NotifyTo); empty is every owner and administrator, as
	// for all other messages. Kept in bell.json; an older titand ignores it
	// and shows the message to every administrator.
	To []string `json:"to,omitempty"`
	// Link is the page of TitanOS the message is about, opened by a tap on
	// its push (PLAN 82-5: a camera's event); empty is the start page.
	Link string `json:"link,omitempty"`
	// Note adds a sentence after the text (NoteHAUnknown); the web UI
	// shows it in the viewer's language. An older titand ignores both.
	Note string `json:"note,omitempty"`
}

// shownTo tells whether the bell of an account shows the message.
func (message Message) shownTo(user string) bool {
	return len(message.To) == 0 || slices.Contains(message.To, user)
}

// Email is where and how mail is sent.
type Email struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	// Security is starttls (usually port 587), tls (465) or none.
	Security string `json:"security"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	From     string `json:"from"`
	To       string `json:"to"`
}

// Ntfy posts to a topic of an ntfy server.
type Ntfy struct {
	Enabled bool `json:"enabled"`
	// URL is the address of the topic, e.g. https://ntfy.sh/my-nas-topic.
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
}

// Telegram sends through a bot.
type Telegram struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token,omitempty"`
	ChatID  string `json:"chatID"`
}

// Discord posts to a channel through its webhook.
type Discord struct {
	Enabled bool   `json:"enabled"`
	Webhook string `json:"webhook,omitempty"`
}

// HomeAssistant sends through a notify service of Home Assistant, such as
// notify.mobile_app_pixel; the connection is the one under Settings › Home Assistant.
type HomeAssistant struct {
	Enabled bool   `json:"enabled"`
	Service string `json:"service"`
	// Connection is the Home Assistant connection by its ID; missing (files
	// of older versions) is the first one.
	Connection string `json:"connection,omitempty"`
}

// HASender is the Home Assistant connections, see package homeassistant.
type HASender interface {
	ActiveOn(connection string) bool
	NotifyOn(ctx context.Context, connection, service, title, message string, data map[string]any) error
}

// Settings is /config/notify/settings.json.
type Settings struct {
	// Language of what is sent out: de or en.
	Language string `json:"language"`
	// MinSeverity is the least severe kind of message that is sent out;
	// the web UI shows all of them.
	MinSeverity string   `json:"minSeverity"`
	Email       Email    `json:"email"`
	Ntfy        Ntfy     `json:"ntfy"`
	Telegram    Telegram `json:"telegram"`
	Discord     Discord  `json:"discord"`
	// HomeAssistant is missing in files of older versions: off.
	HomeAssistant HomeAssistant `json:"homeAssistant"`
	// Digest collects the messages and sends them once a day (digest.go);
	// missing in files of older versions: every message at once.
	Digest Digest `json:"digest"`
}

// Manager keeps the messages and sends them out.
type Manager struct {
	store *config.Store
	http  *http.Client
	// confinedHTTP sends to addresses plain users chose; see post.
	confinedHTTP *http.Client
	// Confined says whether an account may only reach public addresses.
	Confined func(user string) bool
	// telegramAPI is where Telegram's bots are reached.
	telegramAPI string
	// sendMail is how a mail gets out; tests replace it.
	sendMail   func(Email, []byte) error
	retryPause time.Duration

	// ha reaches Home Assistant; nil without one.
	ha HASender
	// Push sends to subscribed browsers (package webpush); nil without.
	Push func(message Message, title string)
	// PushTo sends a message of NotifyTo to the devices of one account
	// (the cameras' own kind of push message); ref names the camera. nil
	// sends none.
	PushTo func(user, ref string, message Message, title string)
	// Urgent is told about every warning and error, so that the kept
	// journal is written soon (package logkeep); nil without.
	Urgent func()
	// Observer is told about every warning and error (the KI-Agent may
	// look into it, PLAN 44); nil without. It must not block.
	Observer func(Message)
	// Events is told about every message Notify records (1.76: tasks of
	// the personal Agent that start on messages); nil tells nobody.
	Events func(Message)
	// Audience are the accounts that may get notifications of the NAS on
	// their own channels (owners and administrators); nil sends none.
	Audience func() []string
	// now is the clock; tests replace it.
	now func() time.Time
	// Timezone names the time zone of the NAS as set now, for quiet hours
	// (Go keeps the zone of the start of titand).
	Timezone func() string
	// AccountCreated is when an account was made (zero if unknown): a
	// message meant for an earlier account of the same name stays hidden
	// from it (PLAN 82-3), also when ForgetBell could not reach the bell's
	// file. nil hides nothing.
	AccountCreated func(user string) time.Time
	people         personalStore

	mu       sync.Mutex
	loaded   bool
	settings Settings
	// mutes are the temperature sensors that raise no notification.
	mutes map[string]bool
	// heatShutdown: shut down when a reliable sensor stays too hot (heat_shutdown.go).
	heatShutdown bool
	messages     []Message
	nextID       int
	// bellLoaded says the kept messages were read (bell_keep.go).
	bellLoaded bool
	bellWrite  sync.Mutex
	// bellPending counts bell writes still running in the background.
	bellPending sync.WaitGroup
	// pending are the messages waiting for the daily summary (RAM only).
	pending    []Message
	digestSent time.Time
}

// NewManager returns a manager without any channel set up.
func NewManager(store *config.Store) *Manager {
	return &Manager{
		store: store, http: &http.Client{Timeout: 20 * time.Second}, confinedHTTP: confinedClient(), telegramAPI: "https://api.telegram.org",
		sendMail: sendMail, retryPause: 10 * time.Second, now: time.Now, settings: Settings{Language: "en", MinSeverity: Warning}, nextID: 1,
	}
}

// SetHomeAssistant connects the Home Assistant channel.
func (m *Manager) SetHomeAssistant(ha HASender) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ha = ha
}

// haSend sends through Home Assistant.
func (m *Manager) haSend(cfg HomeAssistant, title, text string, data map[string]any) error {
	m.mu.Lock()
	ha := m.ha
	m.mu.Unlock()
	if ha == nil || !ha.ActiveOn(cfg.Connection) {
		return invalid("Home Assistant is not set up under Settings › Home Assistant")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return ha.NotifyOn(ctx, cfg.Connection, cfg.Service, title, text, data)
}

var (
	haService    = regexp.MustCompile(`^notify\.[a-z0-9_]{1,64}$`)
	haConnection = regexp.MustCompile(`^(|main|[a-z0-9]{8})$`)
)

// Load reads the settings from /config.
func (m *Manager) Load() error {
	settings := Settings{Language: "en", MinSeverity: Warning}
	err := m.store.ReadJSON(settingsFile, &settings)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.loadMutesLocked(); err != nil {
		return err
	}
	if err := m.loadHeatLocked(); err != nil {
		return err
	}
	m.settings, m.loaded = settings, true
	return nil
}

// Settings returns the settings with the secrets left out; for each one
// the second value says whether it is set.
func (m *Manager) Settings() (Settings, map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings := m.settings
	set := map[string]bool{
		"email": settings.Email.Password != "", "ntfy": settings.Ntfy.Token != "",
		"telegram": settings.Telegram.Token != "", "discord": settings.Discord.Webhook != "",
	}
	settings.Email.Password, settings.Ntfy.Token, settings.Telegram.Token, settings.Discord.Webhook = "", "", "", ""
	return settings, set
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func webAddress(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" && len(address) <= 500
}

// SetSettings stores new settings. A secret that is left empty keeps its
// stored value: the web UI never gets the old one to send back. To drop
// one, its channel is named in clear.
func (m *Manager) SetSettings(settings Settings, clear ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return ErrNotLoaded
	}
	old := m.settings
	for _, channel := range clear {
		switch channel {
		case "email":
			old.Email.Password = ""
		case "ntfy":
			old.Ntfy.Token = ""
		case "telegram":
			old.Telegram.Token = ""
		case "discord":
			old.Discord.Webhook = ""
		}
	}
	keepOld := func(new *string, stored string) {
		if *new == "" {
			*new = stored
		}
	}
	keepOld(&settings.Email.Password, old.Email.Password)
	keepOld(&settings.Ntfy.Token, old.Ntfy.Token)
	keepOld(&settings.Telegram.Token, old.Telegram.Token)
	keepOld(&settings.Discord.Webhook, old.Discord.Webhook)

	if settings.Language != "de" && settings.Language != "en" {
		return invalid("language")
	}
	if settings.MinSeverity != Info && settings.MinSeverity != Warning && settings.MinSeverity != Error {
		return invalid("severity")
	}
	if e := settings.Email; e.Enabled {
		if e.Host == "" || strings.ContainsAny(e.Host, " /\r\n") || e.Port < 1 || e.Port > 65535 {
			return invalid("mail server")
		}
		if e.Security != "starttls" && e.Security != "tls" && e.Security != "none" {
			return invalid("mail security")
		}
		for _, address := range []string{e.From, e.To} {
			if _, err := mail.ParseAddress(address); err != nil {
				return invalid("mail address %q", address)
			}
		}
	}
	if settings.Ntfy.Enabled && !webAddress(settings.Ntfy.URL) {
		return invalid("ntfy address")
	}
	if t := settings.Telegram; t.Enabled && (t.Token == "" || t.ChatID == "" || strings.ContainsAny(t.Token, "/ \r\n")) {
		return invalid("Telegram bot token or chat")
	}
	if settings.Discord.Enabled && !webAddress(settings.Discord.Webhook) {
		return invalid("Discord webhook")
	}
	if settings.HomeAssistant.Enabled && !haService.MatchString(settings.HomeAssistant.Service) {
		return invalid("Home Assistant service, e.g. notify.mobile_app_phone")
	}
	if !haConnection.MatchString(settings.HomeAssistant.Connection) {
		return invalid("Home Assistant connection")
	}
	if d := settings.Digest; d.Enabled && !digestTime.MatchString(d.Time) {
		return invalid("time of the daily summary")
	}
	if err := m.store.WriteJSON(settingsFile, settings); err != nil {
		return err
	}
	m.settings = settings
	return nil
}

// MessagesFor returns the messages the bell of an account shows, the
// newest first: all but those meant for other accounts (Message.To).
func (m *Manager) MessagesFor(user string) []Message {
	return m.shownTo(m.Messages(), user)
}

func (m *Manager) shownTo(messages []Message, user string) []Message {
	var created time.Time
	if m.AccountCreated != nil {
		created = m.AccountCreated(user)
	}
	return slices.DeleteFunc(messages, func(message Message) bool {
		if !message.shownTo(user) {
			return true
		}
		// Meant for some accounts only and older than this account: it
		// was for an earlier account of the same name.
		return len(message.To) > 0 && !created.IsZero() && message.Time.Before(created)
	})
}

// Messages returns every message kept for the web UI, the newest first,
// also those meant for some accounts only: for counts, never to show to
// one account (MessagesFor).
func (m *Manager) Messages() []Message {
	// The folder first: m.mu is never held while asking for it.
	dir := m.bellDir()
	m.mu.Lock()
	defer m.mu.Unlock()
	if dir != "" {
		m.loadBellLocked(dir)
	}
	return m.newestFirstLocked()
}

func (m *Manager) newestFirstLocked() []Message {
	list := make([]Message, len(m.messages))
	for i, message := range m.messages {
		list[len(list)-1-i] = message
	}
	return list
}

// CachedMessagesFor is MessagesFor without reading the volume, which could
// wake its disks; complete is false while the messages of before the last
// start are not there.
func (m *Manager) CachedMessagesFor(user string) (messages []Message, complete bool) {
	m.mu.Lock()
	messages, complete = m.newestFirstLocked(), m.bellLoaded
	m.mu.Unlock()
	return m.shownTo(messages, user), complete
}

// Latest returns a revision that changes when messages are added or dismissed.
// The web UI asks for the list again when it changes.
func (m *Manager) Latest() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nextID - 1
}

// Dismiss removes only the messages the account has seen. New arrivals are
// kept, and so are messages its bell does not show. A message for every
// administrator goes for all of them, as before; a message for some
// accounts (Message.To) only leaves the bell of this one.
func (m *Manager) Dismiss(user string, ids []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := false
	kept := make([]Message, 0, len(m.messages))
	for _, message := range m.messages {
		if !slices.Contains(ids, message.ID) || !message.shownTo(user) {
			kept = append(kept, message)
			continue
		}
		changed = true
		if len(message.To) == 0 {
			continue
		}
		// Never kept with an empty list: that would show it to everyone.
		message.To = slices.DeleteFunc(slices.Clone(message.To), func(name string) bool { return name == user })
		if len(message.To) > 0 {
			kept = append(kept, message)
		}
	}
	if changed {
		m.messages = kept
		m.nextID++ // Also refresh the list in other open browsers.
		m.goKeepBell()
	}
}

// ForgetBell takes a deleted account off the messages meant for some
// accounts only: an account made later under the same name must not find
// them in its bell (PLAN 82-3). A message left for nobody goes; it is
// never kept with an empty list, which would show it to everyone.
func (m *Manager) ForgetBell(user string) {
	// The folder first: m.mu is never held while asking for it.
	dir := m.bellDir()
	m.mu.Lock()
	defer m.mu.Unlock()
	if dir != "" {
		m.loadBellLocked(dir)
	}
	changed := false
	kept := make([]Message, 0, len(m.messages))
	for _, message := range m.messages {
		if !slices.Contains(message.To, user) {
			kept = append(kept, message)
			continue
		}
		changed = true
		message.To = slices.DeleteFunc(slices.Clone(message.To), func(name string) bool { return name == user })
		if len(message.To) > 0 {
			kept = append(kept, message)
		}
	}
	if changed {
		m.messages = kept
		m.nextID++
		m.goKeepBell()
	}
}

// Loaded says whether the settings were read from /config.
func (m *Manager) Loaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded
}

var rank = map[string]int{Info: 0, Warning: 1, Error: 2}

func eventLink(kind, subject string) string {
	switch {
	case strings.HasPrefix(kind, "config_backup_"):
		return "/settings/backups/configuration"
	case kind == "backup_failed", kind == "backup_check_failed", kind == "backup_probe_failed",
		kind == "backup_overdue", kind == "backup_incomplete", kind == "backup_recovered", kind == "backup_space_freed":
		return "/settings/backups/data#backup-" + url.PathEscape(subject)
	case strings.HasPrefix(kind, "update_"):
		return "/settings/updates"
	case strings.HasPrefix(kind, "volume_"):
		return "/storage#volume-" + url.PathEscape(subject)
	case kind == "disk_hot" || kind == "disk_wear" || kind == "disk_unhealthy":
		name, _, _ := strings.Cut(subject, " (")
		return "/storage#disk-" + url.PathEscape(name)
	default:
		return ""
	}
}

// Notify records an event and sends it out where that is set up. kind and
// subject pick the wording; see texts.go.
func (m *Manager) Notify(severity, kind, subject string) {
	m.mu.Lock()
	settings := m.settings
	title, text := wording(settings.Language, kind, subject)
	message := Message{ID: m.nextID, Time: time.Now(), Severity: severity, Kind: kind, Subject: subject, Title: title, Text: text, Link: eventLink(kind, subject)}
	m.nextID++
	m.messages = append(m.messages, message)
	if len(m.messages) > keep {
		m.messages = m.messages[len(m.messages)-keep:]
	}
	m.mu.Unlock()
	slog.Info("notification", "severity", severity, "kind", kind, "subject", subject)
	go m.tellPeople(message)
	m.goKeepBell()
	if m.Urgent != nil && rank[severity] >= rank[Warning] {
		m.Urgent()
	}
	// The agent sees every message: warnings for its watch, info messages
	// such as updates or USB disks for its events (PLAN 53).
	if m.Observer != nil {
		go m.Observer(message)
	}
	if m.Events != nil {
		go m.Events(message)
	}
	if rank[severity] >= rank[settings.MinSeverity] {
		if m.collect(settings, message) {
			return
		}
		_ = m.deliver(settings, message, nil) // without a single channel deliver sends in the background and returns nil
		if m.Push != nil {
			hostname, _ := os.Hostname()
			m.Push(message, "["+hostname+"] "+message.Title)
		}
	}
}

// ErrNoChannel means no way out is switched on.
var ErrNoChannel = errors.New("notify: no channel switched on")

// SendReport sends a summary (the health report) through every channel that
// is on, whatever "send from" says, and to subscribed devices. It does not
// go into the bell.
func (m *Manager) SendReport(title, text string) error {
	m.mu.Lock()
	settings := m.settings
	m.mu.Unlock()
	message := Message{Time: time.Now(), Severity: Info, Kind: "health_report", Title: title, Text: text}
	any := settings.Email.Enabled || settings.Ntfy.Enabled || settings.Telegram.Enabled || settings.Discord.Enabled || settings.HomeAssistant.Enabled
	if !any && m.Push == nil {
		return ErrNoChannel
	}
	_ = m.deliver(settings, message, nil) // without a single channel deliver sends in the background and returns nil
	if m.Push != nil {
		hostname, _ := os.Hostname()
		m.Push(message, "["+hostname+"] "+title)
	}
	return nil
}

// Wording is the title and text of a kind of message in the language of
// the settings.
func (m *Manager) Wording(kind, subject string) (string, string) {
	m.mu.Lock()
	language := m.settings.Language
	m.mu.Unlock()
	return wording(language, kind, subject)
}

// language is the language of what is sent out.
func (m *Manager) language() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings.Language
}

// Test sends a test message through one channel and reports what went wrong.
func (m *Manager) Test(channel string) error {
	m.mu.Lock()
	settings := m.settings
	m.mu.Unlock()
	title, text := wording(settings.Language, "test", "")
	return m.deliver(settings, Message{Time: time.Now(), Severity: Info, Kind: "test", Title: title, Text: text}, &channel)
}

// deliver sends a message through the enabled channels in the background,
// three attempts each; or through the one named, enabled or not, once and
// while the caller waits.
func (m *Manager) deliver(settings Settings, message Message, only *string) error {
	hostname, _ := os.Hostname()
	title := "[" + hostname + "] " + message.Title
	channels := map[string]func() error{
		"email":    func() error { return m.mail(settings.Email, title, message.Text) },
		"ntfy":     func() error { return m.ntfy(settings.Ntfy, title, message) },
		"telegram": func() error { return m.telegram(settings.Telegram, title+"\n\n"+message.Text) },
		"discord":  func() error { return m.discord(settings.Discord, "**"+title+"**\n"+message.Text, false) },
		"homeassistant": func() error {
			return m.haSend(settings.HomeAssistant, title, message.Text, haPriority(message.Severity))
		},
	}
	enabled := map[string]bool{"email": settings.Email.Enabled, "ntfy": settings.Ntfy.Enabled, "telegram": settings.Telegram.Enabled, "discord": settings.Discord.Enabled, "homeassistant": settings.HomeAssistant.Enabled}
	if only != nil {
		send, known := channels[*only]
		if !known {
			return invalid("channel")
		}
		return send()
	}
	for name, send := range channels {
		if enabled[name] {
			m.dispatch(name, send)
		}
	}
	return nil
}

// dispatch sends through one channel in the background, three attempts.
// Each channel on its own: one that hangs does not hold up the others.
func (m *Manager) dispatch(name string, send func() error) {
	go func() {
		var err error
		for attempt := range 3 {
			if err = send(); err == nil {
				return
			}
			time.Sleep(time.Duration(attempt+1) * m.retryPause)
		}
		slog.Error("notification not delivered", "channel", name, "err", err)
	}()
}

// haPriority makes errors arrive at once on phones of the Home Assistant app.
func haPriority(severity string) map[string]any {
	if severity != Error {
		return map[string]any{}
	}
	return map[string]any{"priority": "high", "ttl": 0, "push": map[string]any{"interruption-level": "time-sensitive"}}
}

// post sends a request and treats every answer but a success as an error.
// A confined request (an address a plain user chose) only goes to public
// addresses, follows no redirect and does not report what the server said,
// so that the NAS cannot be used to look into the home network.
func (m *Manager) post(address string, header map[string]string, body []byte, confined bool) error {
	req, err := http.NewRequest(http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range header {
		req.Header.Set(name, value)
	}
	client := m.http
	if confined {
		client = m.confinedHTTP
	}
	res, err := client.Do(req)
	if err != nil {
		// The address may hold a token; do not carry it into the log.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return urlErr.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		if confined {
			return fmt.Errorf("the server answered %s", res.Status)
		}
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("the server answered %s: %s", res.Status, strings.TrimSpace(string(detail)))
	}
	return nil
}

func (m *Manager) ntfy(cfg Ntfy, title string, message Message) error {
	return m.ntfyPost(cfg, title, message.Severity, message.Text, nil, false)
}

// ntfyPost publishes to a topic; extra adds headers such as Click or Actions.
func (m *Manager) ntfyPost(cfg Ntfy, title, severity, text string, extra map[string]string, confined bool) error {
	header := map[string]string{"Title": title, "Priority": map[string]string{Info: "default", Warning: "high", Error: "urgent"}[severity], "Tags": "floppy_disk"}
	for name, value := range extra {
		header[name] = value
	}
	if cfg.Token != "" {
		header["Authorization"] = "Bearer " + cfg.Token
	}
	return m.post(cfg.URL, header, []byte(text), confined)
}

func (m *Manager) telegram(cfg Telegram, text string) error {
	body, _ := json.Marshal(map[string]string{"chat_id": cfg.ChatID, "text": text})
	return m.post(m.telegramAPI+"/bot"+cfg.Token+"/sendMessage", map[string]string{"Content-Type": "application/json"}, body, false)
}

func (m *Manager) discord(cfg Discord, content string, confined bool) error {
	body, _ := json.Marshal(map[string]string{"content": content})
	return m.post(cfg.Webhook, map[string]string{"Content-Type": "application/json"}, body, confined)
}

func (m *Manager) mail(cfg Email, subject, text string) error {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n",
		from.String(), cfg.To, encodeHeader(subject), time.Now().Format(time.RFC1123Z), strings.ReplaceAll(text, "\n", "\r\n"))
	return m.sendMail(cfg, []byte(b.String()))
}

// encodeHeader writes a header value with characters outside ASCII the way mail expects.
func encodeHeader(value string) string {
	return mime.QEncoding.Encode("utf-8", value)
}

// sendMail hands a message to the mail server.
func sendMail(cfg Email, message []byte) error {
	address := net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))
	from, _ := mail.ParseAddress(cfg.From)
	to, err := mail.ParseAddress(cfg.To)
	if err != nil {
		return err
	}
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	if cfg.Security == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{ServerName: cfg.Host})
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer func() { _ = client.Close() }() // the mail was handed over already or failed before
	if cfg.Security == "starttls" {
		if err := client.StartTLS(&tls.Config{ServerName: cfg.Host}); err != nil {
			return err
		}
	}
	// A password never goes over a connection that is not encrypted.
	if cfg.Username != "" && cfg.Security != "none" {
		if err := client.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to.Address); err != nil {
		return err
	}
	body, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := body.Write(message); err != nil {
		return err
	}
	if err := body.Close(); err != nil {
		return err
	}
	// The server has taken the message: a failed goodbye must not report
	// a failure, or the caller sends the same mail again.
	_ = client.Quit()
	return nil
}

// confinedClient connects to public addresses only and follows no redirect.
func confinedClient() *http.Client {
	client := httpfetch.NewClient(httpfetch.Policy{Allow: func(a netip.AddrPort) bool { return public(a.Addr()) }})
	client.Timeout = 20 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

// public is the rule for confined accounts; other outbound requests made for
// an account (file downloads from a link) share it through netguard.
// Not the networks of the NAS either: with IPv6 the home network has
// public addresses (security review of 1.05).
func public(addr netip.Addr) bool { return netguard.Confined(addr, nil) }
