package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The watcher keeps one WebSocket connection to Home Assistant while
// something is watched: state changes of the entities automations name,
// and events other parts of TitanOS subscribe to. State changes are kept in
// memory; automations read them like their other event sources, so a short
// change between two looks is not lost. Nothing is replayed after the
// connection was down.

// Transition is one change of an entity's state.
type Transition struct {
	// Mark orders transitions across restarts of titand: start time of the
	// process and a counter, fixed width so that strings compare in order.
	Mark   string
	Entity string
	From   string
	To     string
	Time   time.Time
}

// keepTransitions is how many changes are kept per entity.
const keepTransitions = 20

type watchState struct {
	mu sync.Mutex
	// entities are what is watched: the union of sources, each a part of
	// TitanOS with its own list (the agent's automations, the NVR's
	// conditions), so that one does not drop the other's (PLAN 83).
	entities []string
	sources  map[string][]string
	// current is the last known state of each watched entity while the
	// connection stands: read once when it opens, then every change. Empty
	// while not connected: a state that may be old counts as unknown.
	current          map[string]string
	transitions      map[string][]Transition
	boot             int64
	counter          int64
	connected        bool
	lastError        string
	lastConnected    time.Time
	lastDisconnected time.Time
	dropped          uint64
	// MQTT publisher state, kept here for one lock.
	mqttConnected bool
	mqttError     string
	// wake is closed when what is watched changes.
	wake chan struct{}
	// onChange hears every recorded change (OnTransition).
	onChange func(Transition)
}

func (w *watchState) init() {
	if w.transitions == nil {
		w.transitions = map[string][]Transition{}
		w.sources = map[string][]string{}
		w.current = map[string]string{}
		w.boot = time.Now().UnixNano()
		w.wake = make(chan struct{})
	}
}

func (w *watchState) changed() {
	close(w.wake)
	w.wake = make(chan struct{})
}

// Sources of watched entities; a Kyce instance watches under
// WatchKyce + its account.
const (
	WatchNVR  = "nvr"
	WatchKyce = "kyce:"
)

// OnTransition calls fn after every recorded change of a watched entity,
// outside the watcher's lock; nil stops it. fn must not block.
func (m *Manager) OnTransition(fn func(Transition)) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	m.watch.onChange = fn
}

// SetWatchedFor sets the entities one part of TitanOS watches; the watcher
// follows all parts' entities together.
func (m *Manager) SetWatchedFor(source string, entities []string) {
	entities = slices.Compact(slices.Sorted(slices.Values(slices.DeleteFunc(slices.Clone(entities), func(e string) bool { return !ValidEntity(e) }))))
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	m.watch.init()
	if len(entities) == 0 {
		delete(m.watch.sources, source)
	} else {
		m.watch.sources[source] = entities
	}
	var all []string
	for _, list := range m.watch.sources {
		all = append(all, list...)
	}
	all = slices.Compact(slices.Sorted(slices.Values(all)))
	if slices.Equal(all, m.watch.entities) {
		return
	}
	m.watch.entities = all
	m.watch.changed()
}

// Current returns the state of a watched entity as Home Assistant has it
// now; ok is false while the connection is down or the entity was not
// read yet (or is not watched, or gone in Home Assistant).
func (m *Manager) Current(entity string) (state string, ok bool) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	if !m.watch.connected {
		return "", false
	}
	state, ok = m.watch.current[entity]
	return state, ok
}

// setCurrent keeps the state of an entity; "" (gone) forgets it.
func (m *Manager) setCurrent(entity, state string) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	m.watch.init()
	if state == "" {
		delete(m.watch.current, entity)
		return
	}
	m.watch.current[entity] = state
}

// Transitions returns the recorded changes of an entity after mark, oldest
// first, and the newest mark known for it ("" if none).
func (m *Manager) Transitions(entity, after string) ([]Transition, string) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	m.watch.init()
	list := m.watch.transitions[entity]
	newest := ""
	if len(list) > 0 {
		newest = list[len(list)-1].Mark
	}
	var since []Transition
	for _, t := range list {
		if t.Mark > after {
			since = append(since, t)
		}
	}
	return since, newest
}

// WatchStatus says whether the watcher is connected, and the last error.
func (m *Manager) WatchStatus() (bool, string) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	return m.watch.connected, m.watch.lastError
}

func (m *Manager) record(entity, from, to string) {
	m.watch.mu.Lock()
	t := m.recordLocked(entity, from, to)
	fn := m.watch.onChange
	m.watch.mu.Unlock()
	if fn != nil {
		fn(t)
	}
}

func (m *Manager) recordLocked(entity, from, to string) Transition {
	m.watch.counter++
	t := Transition{Mark: fmt.Sprintf("%020d/%020d", m.watch.boot, m.watch.counter), Entity: entity, From: from, To: to, Time: time.Now()}
	list := append(m.watch.transitions[entity], t)
	if len(list) > keepTransitions {
		m.watch.dropped++
		list = list[len(list)-keepTransitions:]
	}
	m.watch.transitions[entity] = list
	return t
}

// Run keeps the connection while something is watched, until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		m.watch.mu.Lock()
		m.watch.init()
		wake := m.watch.wake
		entities := slices.Clone(m.watch.entities)
		m.watch.mu.Unlock()
		settingsChanged := m.Changed()
		if !m.Active() || len(entities) == 0 {
			m.setConnected(false, "")
			select {
			case <-ctx.Done():
			case <-wake:
			case <-settingsChanged:
			}
			continue
		}
		started := time.Now()
		err := m.session(ctx, entities, wake, settingsChanged)
		m.setConnected(false, errorText(err))
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errResubscribe) {
			backoff = 5 * time.Second
			continue
		}
		if time.Since(started) > time.Minute {
			backoff = 5 * time.Second
		}
		slog.Warn("Home Assistant connection lost", "err", err, "retry", backoff)
		select {
		case <-ctx.Done():
		case <-settingsChanged:
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 5*time.Minute)
	}
}

func errorText(err error) string {
	if err == nil || errors.Is(err, errResubscribe) {
		return ""
	}
	return err.Error()
}

func (m *Manager) setConnected(connected bool, lastError string) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	if connected && !m.watch.connected {
		m.watch.lastConnected = time.Now()
	}
	if !connected && m.watch.connected {
		m.watch.lastDisconnected = time.Now()
	}
	if !connected {
		// What was read over the connection that ended may be old by now.
		clear(m.watch.current)
	}
	m.watch.connected, m.watch.lastError = connected, lastError
}

var errResubscribe = errors.New("what is watched changed")

// session is one connection: authenticate, subscribe, read until something
// changes or the connection breaks.
func (m *Manager) session(ctx context.Context, entities []string, wake, settingsChanged <-chan struct{}) error {
	conn, err := m.wsOpen(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	write := func(v any) error {
		data, _ := json.Marshal(v)
		writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return conn.Write(writeCtx, websocket.MessageText, data)
	}
	id := 0
	triggerID := -1
	if len(entities) > 0 {
		id++
		triggerID = id
		if err := write(map[string]any{"id": id, "type": "subscribe_trigger", "trigger": map[string]any{"platform": "state", "entity_id": entities}}); err != nil {
			return err
		}
	}
	// Reading happens on its own goroutine, from before the states are
	// read over REST: Home Assistant's pings are answered meanwhile (it
	// ends a connection that does not answer). This one waits for changes
	// and keeps the connection alive.
	type message struct {
		ID      int    `json:"id"`
		Type    string `json:"type"`
		Success *bool  `json:"success"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
		Event json.RawMessage `json:"event"`
	}
	messages := make(chan message, 64)
	readErr := make(chan error, 1)
	readCtx, stopReading := context.WithCancel(ctx)
	defer stopReading()
	go func() {
		for {
			_, data, err := conn.Read(readCtx)
			if err != nil {
				readErr <- err
				return
			}
			var msg message
			if json.Unmarshal(data, &msg) == nil {
				select {
				case messages <- msg:
				case <-readCtx.Done():
					return
				}
			}
		}
	}()
	m.setConnected(true, "")
	// The states as they are now, read after subscribing: a change in
	// between comes as an event after this and wins (PLAN 83; the events
	// wait in messages until the states are read). An entity
	// that cannot be read stays unknown.
	for _, entity := range entities {
		stateCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		state, err := m.State(stateCtx, entity)
		cancel()
		if err == nil {
			m.setCurrent(entity, state.State)
		}
	}

	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return ctx.Err()
		case <-wake:
			conn.Close(websocket.StatusNormalClosure, "")
			return errResubscribe
		case <-settingsChanged:
			conn.Close(websocket.StatusNormalClosure, "")
			return errResubscribe
		case err := <-readErr:
			return fmt.Errorf("%w: %v", ErrUnreachable, err)
		case <-ping.C:
			pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return fmt.Errorf("%w: no answer: %v", ErrUnreachable, err)
			}
		case msg := <-messages:
			switch {
			case msg.Type == "result" && msg.Success != nil && !*msg.Success:
				detail := ""
				if msg.Error != nil {
					detail = msg.Error.Message
				}
				return fmt.Errorf("%w: subscription refused: %s", ErrUnreachable, detail)
			case msg.Type == "event" && msg.ID == triggerID:
				var ev struct {
					Variables struct {
						Trigger struct {
							EntityID  string `json:"entity_id"`
							FromState *State `json:"from_state"`
							ToState   *State `json:"to_state"`
						} `json:"trigger"`
					} `json:"variables"`
				}
				if json.Unmarshal(msg.Event, &ev) == nil {
					tr := ev.Variables.Trigger
					from, to := "", ""
					if tr.FromState != nil {
						from = tr.FromState.State
					}
					if tr.ToState != nil {
						to = tr.ToState.State
					}
					if tr.EntityID != "" {
						m.setCurrent(tr.EntityID, to)
					}
					// Only real state changes, not attribute updates.
					if tr.EntityID != "" && from != to {
						m.record(tr.EntityID, from, to)
					}
				}
			}
		}
	}
}

// Match says whether a transition fits a trigger: to and from are states to
// look for (empty: any); above and below are thresholds crossed by numeric
// states (nil: none).
func Match(t Transition, from, to string, above, below *float64) bool {
	if to != "" && t.To != to || from != "" && t.From != from {
		return false
	}
	number := func(s string) (float64, bool) {
		v, err := strconv.ParseFloat(s, 64)
		return v, err == nil
	}
	if above != nil {
		now, ok := number(t.To)
		before, wasNumber := number(t.From)
		if !ok || now <= *above || wasNumber && before > *above {
			return false
		}
	}
	if below != nil {
		now, ok := number(t.To)
		before, wasNumber := number(t.From)
		if !ok || now >= *below || wasNumber && before < *below {
			return false
		}
	}
	return true
}

// Diagnostics contains no entity contents or credentials. Dropped counts ring
// buffer eviction, not necessarily missed events; clients must distinguish it.
func (m *Manager) Diagnostics() map[string]any {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	return map[string]any{"connected": m.watch.connected, "lastConnected": m.watch.lastConnected, "lastDisconnected": m.watch.lastDisconnected, "evictedTransitions": m.watch.dropped, "watchedEntities": len(m.watch.entities), "replaysOutages": false}
}
