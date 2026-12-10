package nod

// Nod from the App Store (1.99, decision of the owner 10.12.2026, docs/NOD.md
// "Nod aus dem App Store"): a newer Nod comes without a TitanOS release,
// through the built-in App Store source TitanOS-Apps. Its workflow builds
// Nod's newest release, probes the images and writes nod/nod.json with the
// version and the digests of the three images; the catalog of titand
// fetches it with the apps (after the start and once a day, only from the
// built-in source, never from one the administrator added) and this file
// checks it strictly before offering it. Installing it is Update with a
// copy of every database first. version.json stays the floor: a
// description never takes a Nod below it or below the Nod already chosen.
// (1.98 had a signed channel of its own instead, nod-stable; it was never
// published.)

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DescriptionKind marks nod/nod.json.
const DescriptionKind = "titanos-nod"

const maxDescription = 64 << 10

// Description is nod/nod.json of TitanOS-Apps. Fields it does not know are
// ignored, so that a new field there does not stop the updates of older NAS.
type Description struct {
	Schema     int    `json:"schema"`
	Kind       string `json:"kind"`
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	Commit     string `json:"commit"`
	MinTitanOS string `json:"minTitanOS"`
	Images     Images `json:"images"`
	// Postgres is the database image; it must be the one titand pins
	// (PostgresImage): a description never changes the database.
	Postgres string `json:"postgres"`
	Icon     string `json:"icon"`
}

// Errors of the App Store description.
var (
	ErrNoDescription = errors.New("nod: the App Store has no description of Nod yet")
	ErrManifest      = errors.New("nod: invalid description")
	ErrTitanOS       = errors.New("nod: this Nod needs a newer TitanOS")
	ErrOlder         = errors.New("nod: the description is not newer")
	ErrNoUpdate      = errors.New("nod: no newer Nod available")
)

var (
	storeRef  = regexp.MustCompile(`^ghcr\.io/ra5on/titanos-nod-(server|browser|workspace)@sha256:[0-9a-f]{64}$`)
	commitRE  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	versionRE = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)
)

// Catalog reads Nod's description from the App Store.
type Catalog struct {
	// Read is nod/nod.json of the built-in source as last fetched.
	Read func() ([]byte, bool)
	// Refresh fetches the built-in source now ("Nach Updates suchen").
	Refresh func(ctx context.Context)
	// TitanOS is the running version (e.g. 1.99.0).
	TitanOS string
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

// Verify checks a description: schema and kind, version and tag, the three
// images of TitanOS's own repositories pinned by digest, the database
// titand pins, a TitanOS new enough, and a Nod newer than floor.
func Verify(data []byte, titanos, floor string) (Version, error) {
	bad := func(what string) (Version, error) { return Version{}, fmt.Errorf("%w: %s", ErrManifest, what) }
	if len(data) == 0 || len(data) > maxDescription {
		return bad("size")
	}
	var d Description
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&d); err != nil {
		return Version{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	if dec.More() {
		return bad("more than one object")
	}
	if d.Schema != 1 || d.Kind != DescriptionKind {
		return bad("not a description of Nod")
	}
	if _, ok := semver(d.Version); !ok || strings.HasPrefix(d.Version, "v") || d.Tag != "nod-v"+d.Version {
		return bad("version or tag")
	}
	if !commitRE.MatchString(d.Commit) {
		return bad("commit")
	}
	for part, ref := range map[string]string{"server": d.Images.Server, "browser": d.Images.Browser, "workspace": d.Images.Workspace} {
		match := storeRef.FindStringSubmatch(ref)
		if match == nil || match[1] != part {
			return bad("image " + part)
		}
	}
	if d.Postgres != "" && d.Postgres != PostgresImage {
		return bad("database image")
	}
	if d.Icon != "" {
		if u, err := url.Parse(d.Icon); err != nil || u.Scheme != "https" || u.Host == "" {
			return bad("icon")
		}
	}
	if _, ok := semver(d.MinTitanOS); !ok {
		return bad("minTitanOS")
	}
	// A development build ("dev") takes what the App Store offers.
	if _, ok := semver(titanos); ok && compareVersions(titanos, d.MinTitanOS) < 0 {
		return Version{}, fmt.Errorf("%w: %s, this NAS runs %s", ErrTitanOS, d.MinTitanOS, titanos)
	}
	if compareVersions(d.Version, floor) <= 0 {
		return Version{}, fmt.Errorf("%w: %s, here %s", ErrOlder, d.Version, floor)
	}
	return Version{Version: d.Version, Tag: d.Tag, Commit: d.Commit, Images: d.Images}, nil
}

// Latest reads the description (after fetching the App Store again when
// refresh is set) and verifies it against floor.
func (c *Catalog) Latest(ctx context.Context, floor string, refresh bool) (Version, error) {
	if refresh && c.Refresh != nil {
		c.Refresh(ctx)
	}
	if c.Read == nil {
		return Version{}, ErrNoDescription
	}
	data, ok := c.Read()
	if !ok {
		return Version{}, ErrNoDescription
	}
	return Verify(data, c.TitanOS, floor)
}

// ChannelState is Nod's update state as the pages show it.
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
	// Auto installs a newer Nod by itself at night (off by default).
	Auto bool `json:"auto"`
}

// channelSaved is what the settings keep. The field names are those of
// 1.98, which reads Chosen too: after a fallback to 1.98 its Nods stay on
// the newer version (Nod changes its database and has no way back).
type channelSaved struct {
	// Chosen is the newest Nod the stacks were brought to.
	Chosen *Version `json:"chosen,omitempty"`
	Auto   bool     `json:"auto,omitempty"`
}

// ChannelStatus shows Nod's update state.
func (m *Manager) ChannelStatus() ChannelState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := ChannelState{Current: m.version().Version, Pinned: Pinned().Version, Checked: m.checked, Error: m.checkErr, Auto: m.channel.Auto}
	if m.available != nil && compareVersions(m.available.Version, out.Current) > 0 {
		out.Available = m.available.Version
	}
	return out
}

// CheckChannel looks in the App Store for a newer Nod; refresh fetches
// the App Store first.
func (m *Manager) CheckChannel(ctx context.Context, refresh bool) (ChannelState, error) {
	if m.Catalog == nil {
		return m.ChannelStatus(), ErrNoUpdate
	}
	m.mu.Lock()
	floor := m.version().Version
	m.mu.Unlock()
	v, err := m.Catalog.Latest(ctx, floor, refresh)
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
		// Nothing offered; the Nod that runs keeps running.
		m.available = nil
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
	slog.Info("Nod from the App Store chosen", "version", chosen.Version)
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

// remember keeps v as the chosen Nod when the stacks were brought to it and
// it is newer than the one kept; m.mu is held. So a fallback to an older
// TitanOS keeps the Nods on it (see channelSaved).
func (m *Manager) remember(v Version) {
	if !v.Ready() {
		return
	}
	if c := m.channel.Chosen; c != nil && compareVersions(c.Version, v.Version) >= 0 {
		return
	}
	before := m.channel.Chosen
	kept := v
	m.channel.Chosen = &kept
	if err := m.save(); err != nil {
		m.channel.Chosen = before
		return
	}
	m.chosen.Store(&kept)
}

// channelLoop reads the App Store's description of Nod two minutes after
// the start and then every hour (the catalog fetches it itself after the
// start and once a day; this reads only what it holds). With Auto it
// installs a newer Nod at night (03:00–05:00 local time), so that nobody
// is working with their Nod.
func (m *Manager) channelLoop(ctx context.Context) {
	if m.Catalog == nil {
		return
	}
	wait := 2 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		if !m.anyNod() {
			continue
		}
		state, err := m.CheckChannel(ctx, false)
		if err != nil {
			if !errors.Is(err, ErrNoDescription) {
				slog.Warn("Nod description of the App Store not taken", "err", err)
			}
			continue
		}
		if state.Available == "" || !state.Auto {
			continue
		}
		if h := time.Now().Hour(); h < 3 || h >= 5 {
			// Install in the night.
			wait = min(wait, time.Until(nextNight(time.Now())))
			continue
		}
		if err := m.InstallChannel(); err != nil {
			slog.Warn("Nod not updated automatically", "err", err)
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
