package nod

// The Nod channel (1.98, docs/NOD.md "Updates von Nod"): a newer Nod comes
// without a TitanOS release. The workflow nod-images.yml builds and probes
// Nod's newest release and publishes a signed manifest (nod-manifest.json
// with .minisig) at the rolling release nod-stable and at nod-v<version>.
// titand reads it directly, without GitHub's API, verifies it with the
// update keys of TitanOS (docs/rules/UPDATES.md: no valid signature, no
// installation) and offers it; installing it is Update with a copy of
// every database first. version.json stays the floor: a manifest never
// takes a Nod below it or below the Nod already chosen.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/minisign"
)

// ChannelURL is where the newest signed Nod manifest lies.
const ChannelURL = "https://github.com/ra5on/TitanOS/releases/download/nod-stable/nod-manifest.json"

// ManifestKind marks a Nod manifest; a signed TitanOS manifest has none.
const ManifestKind = "titanos-nod"

const maxNodManifest = 64 << 10

// Manifest is nod-manifest.json.
type Manifest struct {
	Schema     int       `json:"schema"`
	Kind       string    `json:"kind"`
	Version    string    `json:"version"`
	Tag        string    `json:"tag"`
	Commit     string    `json:"commit"`
	MinTitanOS string    `json:"minTitanOS"`
	Published  time.Time `json:"published"`
	Images     Images    `json:"images"`
	Inventory  struct {
		Debian   int `json:"debian"`
		NPM      int `json:"npm"`
		Python   int `json:"python"`
		Packages struct {
			Asset  string `json:"asset"`
			SHA256 string `json:"sha256"`
		} `json:"packages"`
		Licenses struct {
			Asset  string `json:"asset"`
			SHA256 string `json:"sha256"`
		} `json:"licenses"`
	} `json:"inventory"`
}

// Errors of the channel.
var (
	ErrSignature = errors.New("nod: the manifest has no valid signature")
	ErrManifest  = errors.New("nod: invalid manifest")
	ErrTitanOS   = errors.New("nod: this Nod needs a newer TitanOS")
	ErrOlder     = errors.New("nod: the manifest is not newer")
	ErrNoUpdate  = errors.New("nod: no newer Nod available")
)

var (
	channelRef = regexp.MustCompile(`^ghcr\.io/ra5on/titanos-nod-(server|browser|workspace)@sha256:[0-9a-f]{64}$`)
	commitRE   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	versionRE  = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)
)

// Channel fetches and checks the manifests of the Nod channel.
type Channel struct {
	// URL of the manifest; the signature is URL + ".minisig".
	URL string
	// Keys verify the signature: the update keys of TitanOS.
	Keys func() []minisign.PublicKey
	// TitanOS is the running version (e.g. 1.98.0).
	TitanOS string
	Client  *http.Client
}

// semver parses x.y.z (a leading v allowed).
func semver(s string) ([3]int, bool) {
	m := versionRE.FindStringSubmatch(strings.TrimPrefix(s, "v"))
	if m == nil {
		return [3]int{}, false
	}
	var out [3]int
	for i := range 3 {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out, true
}

// compareVersions is -1, 0 or 1; an unparsable version is the lowest.
func compareVersions(a, b string) int {
	va, okA := semver(a)
	vb, okB := semver(b)
	switch {
	case !okA && !okB:
		return 0
	case !okA:
		return -1
	case !okB:
		return 1
	}
	for i := range 3 {
		if va[i] != vb[i] {
			if va[i] < vb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Verify checks a manifest and its signature: a valid signature of an
// update key, a Nod manifest, images of TitanOS's own repositories pinned
// by digest, a TitanOS new enough, and a Nod newer than floor.
func Verify(keys []minisign.PublicKey, data, signature []byte, titanos, floor string) (Version, error) {
	if len(keys) == 0 || minisign.Verify(keys, data, string(signature)) != nil {
		return Version{}, ErrSignature
	}
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if err := dec.Decode(&m); err != nil {
		return Version{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	bad := func(what string) (Version, error) { return Version{}, fmt.Errorf("%w: %s", ErrManifest, what) }
	if m.Schema != 1 || m.Kind != ManifestKind {
		return bad("not a Nod manifest")
	}
	if _, ok := semver(m.Version); !ok || strings.HasPrefix(m.Version, "v") || m.Tag != "nod-v"+m.Version {
		return bad("version or tag")
	}
	if m.Commit != "" && !commitRE.MatchString(m.Commit) {
		return bad("commit")
	}
	for part, ref := range map[string]string{"server": m.Images.Server, "browser": m.Images.Browser, "workspace": m.Images.Workspace} {
		match := channelRef.FindStringSubmatch(ref)
		if match == nil || match[1] != part {
			return bad("image " + part)
		}
	}
	if _, ok := semver(m.MinTitanOS); !ok {
		return bad("minTitanOS")
	}
	// A development build ("dev") takes what the channel offers.
	if _, ok := semver(titanos); ok && compareVersions(titanos, m.MinTitanOS) < 0 {
		return Version{}, fmt.Errorf("%w: %s, this NAS runs %s", ErrTitanOS, m.MinTitanOS, titanos)
	}
	if compareVersions(m.Version, floor) <= 0 {
		return Version{}, fmt.Errorf("%w: %s, here %s", ErrOlder, m.Version, floor)
	}
	return Version{Version: m.Version, Tag: m.Tag, Commit: m.Commit, Images: m.Images}, nil
}

func (c *Channel) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TitanOS/"+c.TitanOS)
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: larger than expected", url)
	}
	return data, nil
}

// Latest fetches the channel's manifest and verifies it against floor.
func (c *Channel) Latest(ctx context.Context, floor string) (Version, error) {
	url := c.URL
	if url == "" {
		url = ChannelURL
	}
	data, err := c.fetch(ctx, url, maxNodManifest)
	if err != nil {
		return Version{}, err
	}
	signature, err := c.fetch(ctx, url+".minisig", 4096)
	if err != nil {
		return Version{}, err
	}
	var keys []minisign.PublicKey
	if c.Keys != nil {
		keys = c.Keys()
	}
	return Verify(keys, data, signature, c.TitanOS, floor)
}

// ChannelState is the channel as the pages show it.
type ChannelState struct {
	// Current is the Nod the stacks are brought to, Pinned the one of
	// this TitanOS release.
	Current string `json:"current"`
	Pinned  string `json:"pinned"`
	// Available is a newer verified Nod ("" none), Checked the last check
	// and Error its failure.
	Available string    `json:"available,omitempty"`
	Checked   time.Time `json:"checked,omitzero"`
	Error     string    `json:"error,omitempty"`
	// Auto installs a newer Nod by itself (off by default).
	Auto bool `json:"auto"`
}

// channelSaved is what the settings keep of the channel.
type channelSaved struct {
	// Chosen is the verified Nod installed over the channel.
	Chosen *Version `json:"chosen,omitempty"`
	Auto   bool     `json:"auto,omitempty"`
}

// ChannelStatus shows the channel.
func (m *Manager) ChannelStatus() ChannelState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := ChannelState{Current: m.version().Version, Pinned: Pinned().Version, Checked: m.checked, Error: m.checkErr, Auto: m.channel.Auto}
	if m.available != nil && compareVersions(m.available.Version, out.Current) > 0 {
		out.Available = m.available.Version
	}
	return out
}

// CheckChannel looks for a newer Nod.
func (m *Manager) CheckChannel(ctx context.Context) (ChannelState, error) {
	if m.Channel == nil {
		return m.ChannelStatus(), ErrNoUpdate
	}
	m.mu.Lock()
	floor := m.version().Version
	m.mu.Unlock()
	v, err := m.Channel.Latest(ctx, floor)
	m.mu.Lock()
	m.checked = time.Now()
	m.checkErr = ""
	switch {
	case err == nil:
		m.available = &v
	case errors.Is(err, ErrOlder):
		m.available = nil
		err = nil
	default:
		m.checkErr = err.Error()
	}
	m.mu.Unlock()
	return m.ChannelStatus(), err
}

// InstallChannel takes the verified newer Nod and brings every Nod to it
// with a copy of each database first (Update).
func (m *Manager) InstallChannel() error {
	m.mu.Lock()
	v := m.available
	if v == nil || compareVersions(v.Version, m.version().Version) <= 0 || !v.Ready() {
		m.mu.Unlock()
		return ErrNoUpdate
	}
	before := m.channel.Chosen
	chosen := *v
	m.channel.Chosen = &chosen
	if err := m.save(); err != nil {
		m.channel.Chosen = before
		m.mu.Unlock()
		return ErrUnavailable
	}
	m.chosen.Store(&chosen)
	m.mu.Unlock()
	if err := m.Update(); err != nil {
		if errors.Is(err, ErrBusy) {
			// Nothing started: stay on the Nod that runs.
			m.mu.Lock()
			m.channel.Chosen = before
			m.chosen.Store(before)
			_ = m.save()
			m.mu.Unlock()
		}
		return err
	}
	slog.Info("Nod from the channel chosen", "version", chosen.Version)
	return nil
}

// SetAuto switches the automatic update of Nod on or off.
func (m *Manager) SetAuto(on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := m.channel.Auto
	m.channel.Auto = on
	if err := m.save(); err != nil {
		m.channel.Auto = before
		return ErrUnavailable
	}
	return nil
}

// channelLoop checks the channel ten minutes after the start and then once
// a day; with Auto it installs a newer Nod, at night (03:00–05:00 local
// time) so that nobody is working with their Nod.
func (m *Manager) channelLoop(ctx context.Context) {
	if m.Channel == nil {
		return
	}
	wait := 10 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 24 * time.Hour
		if !m.anyNod() {
			continue
		}
		state, err := m.CheckChannel(ctx)
		if err != nil {
			slog.Warn("Nod channel not checked", "err", err)
			wait = 6 * time.Hour
			continue
		}
		if state.Available != "" && state.Auto {
			if h := time.Now().Hour(); h < 3 || h >= 5 {
				// Check again in the night.
				wait = time.Until(nextNight(time.Now()))
				m.mu.Unlock()
				continue
			}
			if err := m.InstallChannel(); err != nil {
				slog.Warn("Nod not updated automatically", "err", err)
			}
		}
	}
}

// nextNight is the next 03:10 local time.
func nextNight(now time.Time) time.Time {
	n := time.Date(now.Year(), now.Month(), now.Day(), 3, 10, 0, 0, now.Location())
	if !n.After(now) {
		n = n.AddDate(0, 0, 1)
	}
	return n
}

func (m *Manager) anyNod() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		if !e.Off {
			return true
		}
	}
	return false
}
