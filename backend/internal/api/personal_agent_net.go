package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/nettest"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// Ping and speed test of the personal Agent (1.50, PLAN §137, owner
// 29.11.2026: "ich habe gerade nach einem Ping gefragt, konnte der Agent
// leider nicht … dass er einen Speedtest mal starten kann"). Decisions of
// the round of questions: "Beides wählbar" (Cloudflare by default, or the
// own LibreSpeed server set under Agent-Berechtigungen) and "Beides ohne
// Nachfrage" (both start at auto, adjustable like every right).
//
// Both are measurements of the NAS, not data of the account, so their
// results leave the chat as it was for the internet rule (personalNeutral,
// Net). Where they reach the internet they follow the web search:
//
//   - a ping of a host the person wrote in the chat runs at once; a host
//     the model put together after the chat read account data could carry
//     that data out in a DNS name, so then the person's choice "Internet
//     auch nach gelesenen Daten" decides (ask by default), as for a page;
//   - the speed test takes no free argument (only cloudflare or own), so
//     nothing of the chat can leave with it; it never asks after reading.
//
// Both are capabilities of the NAS: owners and administrators only, as the
// network diagnosis (pinging the home network, filling the line).

const (
	personalPingCap  = "nas.network.ping"
	personalSpeedCap = "nas.network.speedtest"
)

// personalMeasurement is one result card under the answer: a ping or a
// speed test, as measured (never what the model wrote about it).
type personalMeasurement struct {
	Kind string `json:"kind"` // "ping" or "speedtest"
	*nettest.Ping
	*nettest.Speed
	// Unresolved is a ping of a name without an address.
	Unresolved bool `json:"unresolved,omitempty"`
	// Reused is a speed test of the last minutes given again (second
	// review L5), measured at MeasuredAt.
	Reused     bool   `json:"reused,omitempty"`
	MeasuredAt string `json:"measuredAt,omitempty"`
}

// personalSpeedGap is the least time between two speed tests on the NAS.
const personalSpeedGap = 10 * time.Minute

type personalSpeedLast struct {
	at  time.Time
	own string
	res nettest.Speed
}

func (s *Server) personalPing(ctx context.Context, host string) (nettest.Ping, error) {
	if s.personal.ping != nil {
		return s.personal.ping(ctx, host)
	}
	return nettest.Run(ctx, host)
}

func (s *Server) personalSpeed(ctx context.Context, own string) (nettest.Speed, error) {
	progress, _ := ctx.Value(personalProgressKey{}).(func(string))
	if s.personal.speed != nil {
		return s.personal.speed(ctx, own, progress)
	}
	plan := nettest.DefaultPlan
	plan.Progress = progress
	return nettest.Measure(ctx, nil, own, plan)
}

// personalSpeedWait is a speed test asked for within the gap after one of
// another server.
type personalSpeedWait struct{ last, next time.Time }

func (w *personalSpeedWait) Error() string { return "speed test cooldown" }

// personalSpeedOnce runs a speed test at most once per personalSpeedGap on
// the NAS (second review L5): within it the last result of the same server
// comes again (reused, with its time); another server waits.
func (s *Server) personalSpeedOnce(ctx context.Context, own string) (nettest.Speed, time.Time, bool, error) {
	gap := s.personal.speedGap
	if gap == 0 {
		gap = personalSpeedGap
	}
	s.personal.speedMu.Lock()
	last := s.personal.speedLast
	s.personal.speedMu.Unlock()
	now := time.Now()
	if last != nil && now.Sub(last.at) < gap {
		if last.own == own {
			return last.res, last.at, true, nil
		}
		return nettest.Speed{}, time.Time{}, false, &personalSpeedWait{last: last.at, next: last.at.Add(gap)}
	}
	res, err := s.personalSpeed(ctx, own)
	if err != nil {
		return res, now, false, err
	}
	s.personal.speedMu.Lock()
	s.personal.speedLast = &personalSpeedLast{at: now, own: own, res: res}
	s.personal.speedMu.Unlock()
	return res, now, false, nil
}

// personalProgressKey carries the stage callback of a tool inside an
// answer (1.50, the named steps).
type personalProgressKey struct{}

func personalActivityKey(u auth.User, requestID string) string {
	return personalKey(u) + "\x00" + requestID
}

// personalActivitySet notes what an answer does now; a zero Activity
// clears it.
func (s *Server) personalActivitySet(u auth.User, requestID string, a pa.Activity) {
	s.personal.acts.Lock()
	defer s.personal.acts.Unlock()
	key := personalActivityKey(u, requestID)
	if a.Tool == "" {
		delete(s.personal.activity, key)
		return
	}
	if s.personal.activity == nil {
		s.personal.activity = map[string]pa.Activity{}
	}
	s.personal.activity[key] = a
}

func (s *Server) personalActivityStage(u auth.User, requestID, stage string) {
	s.personal.acts.Lock()
	defer s.personal.acts.Unlock()
	key := personalActivityKey(u, requestID)
	if a, ok := s.personal.activity[key]; ok {
		a.Stage = stage
		s.personal.activity[key] = a
	}
}

func (s *Server) personalActivityOf(u auth.User, requestID string) *pa.Activity {
	s.personal.acts.Lock()
	defer s.personal.acts.Unlock()
	if a, ok := s.personal.activity[personalActivityKey(u, requestID)]; ok {
		return &a
	}
	return nil
}

// personalActivityDetail is the short detail of a tool call for the step
// path: what the call is about, in the person's own terms.
func personalActivityDetail(name string, args json.RawMessage) string {
	var a map[string]any
	_ = json.Unmarshal(args, &a)
	str := func(k string) string {
		v, _ := a[k].(string)
		return personalLimitText(strings.TrimSpace(v), 120)
	}
	switch name {
	case "speedtest":
		if str("server") == "own" {
			return "own"
		}
		return "cloudflare"
	case "files_list", "file_read", "document_read", "file_write", "document_edit":
		if p := str("path"); p != "" {
			return p
		}
		return strings.TrimPrefix(str("root"), "share/")
	}
	for _, k := range []string{"host", "query", "url", "place", "team", "container", "vm", "volume", "app", "entity", "title", "subject"} {
		if v := str(k); v != "" {
			return v
		}
	}
	return ""
}

func personalMB(n int64) string {
	return fmt.Sprintf("%.0f MB", float64(n)/1e6)
}

// personalSpeedVolume is what a speed test moves at most, for the card
// and the model.
func personalSpeedVolume() string {
	down, up := nettest.DefaultPlan.Max()
	return "bis " + personalMB(down) + " herunter und " + personalMB(up) + " hoch"
}

func (s *Server) personalNetModelTools(u auth.User) []*personalModelTool {
	if !u.Role.CanAdminister() {
		return nil
	}
	return []*personalModelTool{
		{Name: "ping", Cap: personalPingCap, Area: toolcatalog.AreaNetwork, Net: true, Description: personalToolDE["ping"],
			Params: schema(map[string]any{"host": map[string]any{"type": "string", "minLength": 1, "maxLength": 253, "description": "Host name or IP address the person named, e.g. example.org, 192.168.1.1, 2001:db8::1."}}, "host"),
			read: func(ctx context.Context, _ auth.User, args json.RawMessage) (string, error) {
				var a struct{ Host string }
				if err := toolcatalog.DecodeArgs(args, &a); err != nil {
					return "", err
				}
				host, err := nettest.Host(a.Host)
				if err != nil {
					return "", toolcatalog.Errorf("%s", err.Error())
				}
				p, err := s.personalPing(ctx, host)
				m := personalMeasurement{Kind: "ping", Ping: &p}
				switch {
				case errors.Is(err, nettest.ErrResolve):
					p.Host, m.Unresolved = host, true
				case err != nil:
					return "", toolcatalog.Errorf("the ping could not run: %s", err.Error())
				}
				return personalMeasured(m, personalPingWords(m))
			}},
		{Name: "speedtest", Cap: personalSpeedCap, Area: toolcatalog.AreaNetwork, Net: true, Description: personalToolDE["speedtest"],
			Params: schema(map[string]any{"server": enum("cloudflare (internet, default) or own (the own speed test server in the home network, if one is set). Leave out unless the person names one.", "cloudflare", "own")}),
			read: func(ctx context.Context, _ auth.User, args json.RawMessage) (string, error) {
				var a struct{ Server string }
				if err := toolcatalog.DecodeArgs(args, &a); err != nil {
					return "", err
				}
				settings := s.personalWeb()
				server := a.Server
				if server == "" {
					server = settings.SpeedtestDefault
				}
				own := ""
				if server == "own" {
					if settings.Speedtest == "" {
						if a.Server == "own" {
							return "", toolcatalog.Errorf("no own speed test server is set (Einstellungen › Agent-Berechtigungen › Speedtest des Agenten); without one the test runs with Cloudflare: call speedtest without server")
						}
					} else {
						own = settings.Speedtest
					}
				}
				res, at, reused, err := s.personalSpeedOnce(ctx, own)
				var wait *personalSpeedWait
				switch {
				case errors.Is(err, nettest.ErrBusy):
					return "", toolcatalog.Errorf("Es läuft schon ein Speedtest auf dem NAS; bitte in einer Minute noch einmal. / A speed test is running on the NAS already; try again in a minute.")
				case errors.As(err, &wait):
					return "", toolcatalog.Errorf("Der letzte Speedtest lief um %s; einer höchstens alle 10 Minuten, der nächste ab %s. / One speed test per 10 minutes; the next one from %s.", wait.last.Format("15:04"), wait.next.Format("15:04"), wait.next.Format("15:04"))
				case err != nil && own != "":
					// Second review (info): no address of the own server goes to the model.
					return "", toolcatalog.Errorf("the own speed test server did not answer or is no LibreSpeed server; the address is under Einstellungen › Agent-Berechtigungen › Speedtest des Agenten")
				case err != nil:
					return "", toolcatalog.Errorf("Cloudflare did not answer the speed test; maybe the internet connection of the NAS is down")
				}
				m := personalMeasurement{Kind: "speedtest", Speed: &res, Reused: reused, MeasuredAt: at.Format(time.RFC3339)}
				words := personalSpeedWords(res)
				if reused {
					words += " Wiederverwendet: gemessen um " + at.Format("15:04") + " (ein Speedtest höchstens alle 10 Minuten)."
				}
				return personalMeasured(m, words)
			}},
	}
}

// personalMeasured is the text for the model: the measurement and one
// German sentence it may repeat.
func personalMeasured(m personalMeasurement, words string) (string, error) {
	data, err := json.Marshal(map[string]any{"measurement": m, "summary": words, "note": "Measured by TitanOS just now; give these values, do not round them away. / Gerade gemessen."})
	return string(data), err
}

func personalNum(v float64) string {
	return strings.Replace(strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", v), "0"), "."), ".", ",", 1)
}

func personalPingWords(m personalMeasurement) string {
	p := m.Ping
	switch {
	case m.Unresolved:
		return "Der Name " + p.Host + " ließ sich nicht auflösen: keine Adresse, kein Ping."
	case !p.Reachable:
		return fmt.Sprintf("%s (%s) ist nicht erreichbar: %d von %d Paketen ohne Antwort.", p.Host, p.Address, p.Sent-p.Received, p.Sent)
	}
	return fmt.Sprintf("%s (%s) ist erreichbar: %d von %d Antworten, %s %% Verlust, Antwortzeit %s ms im Mittel (%s bis %s ms).",
		p.Host, p.Address, p.Received, p.Sent, personalNum(p.Loss), personalNum(p.AvgMs), personalNum(p.MinMs), personalNum(p.MaxMs))
}

func personalSpeedWords(r nettest.Speed) string {
	where := r.Name
	if r.Location != "" {
		where += " (" + r.Location + ")"
	}
	text := fmt.Sprintf("Speedtest mit %s: Download %s Mbit/s, Upload %s Mbit/s, Ping %s ms, Jitter %s ms. Verbrauchte Datenmenge: %s herunter, %s hoch.",
		where, personalNum(r.DownloadMbps), personalNum(r.UploadMbps), personalNum(r.LatencyMs), personalNum(r.JitterMs), personalMB(r.DownloadBytes), personalMB(r.UploadBytes))
	if r.Partial {
		text += " Die Zeit reichte nicht für alle Messungen; die Werte sind vorläufig."
	}
	return text
}

// personalMeasurementOf reads the measurement back from a tool result.
func personalMeasurementOf(text string) json.RawMessage {
	var out struct {
		Measurement json.RawMessage `json:"measurement"`
	}
	if json.Unmarshal([]byte(text), &out) != nil || len(out.Measurement) == 0 || out.Measurement[0] != '{' {
		return nil
	}
	return out.Measurement
}

// personalPingPrivate reports whether a ping told something of the home
// network (second review L4): an address that is not public (private,
// loopback, link-local, ULA, CGNAT and Tailscale), a name without an
// address, no reply, or a result that cannot be read. Such a chat counts
// as having read data of the NAS for the internet rule.
func personalPingPrivate(text string) bool {
	var m struct {
		Address    string `json:"address"`
		Reachable  bool   `json:"reachable"`
		Unresolved bool   `json:"unresolved"`
	}
	raw := personalMeasurementOf(text)
	if raw == nil || json.Unmarshal(raw, &m) != nil || m.Unresolved || !m.Reachable {
		return true
	}
	a, err := netip.ParseAddr(m.Address)
	return err != nil || !nettest.Public(a)
}

// personalHostSaid reports whether the person wrote host in the chat as a
// whole word (not as a part of a longer name).
func personalHostSaid(words, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if len(host) < 2 {
		return false
	}
	re, err := regexp.Compile(`(^|[^\p{L}\p{N}.-])\[?` + regexp.QuoteMeta(host) + `\]?($|[^\p{L}\p{N}.-]|\.($|[^\p{L}\p{N}-]))`)
	return err == nil && re.MatchString(strings.ToLower(words))
}

// personalPingFree is the internet rule for one ping inside an answer:
// free in a chat that read nothing; once it read anything (account data
// or the web), only a host the person wrote (second review L4: a page
// could steer the model to probe the home network or to carry something
// out in a DNS name).
func personalPingFree(st *personalTurnState, args json.RawMessage) bool {
	if st.read == "" {
		return true
	}
	var a struct {
		Host string `json:"host"`
	}
	return json.Unmarshal(args, &a) == nil && (personalHostSaid(st.words, a.Host) || personalHostSaid(st.nasSeen.String(), a.Host))
}
