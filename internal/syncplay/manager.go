// Package syncplay lets several devices watch the same video together, as Jellyfin's SyncPlay does. A
// group has a queue, a position and a clock. Its members report when they are ready, and commands say
// at which moment everybody plays, pauses or seeks.
//
// Groups are in memory only: a restart ends them all.
package syncplay

import (
	"cmp"
	"slices"
	"sync"
	"time"
)

// Manager holds the groups. A session is one device that is signed in, and is in one group at most.
type Manager struct {
	mu     sync.Mutex
	groups map[string]*group
	of     map[string]*group
	now    func() time.Time
	send   func(session, kind string, data any)
}

// New returns a Manager. send hands a message to a device and must not wait for it, because every
// group is held up meanwhile.
func New(now func() time.Time, send func(session, kind string, data any)) *Manager {
	return &Manager{groups: map[string]*group{}, of: map[string]*group{}, now: now, send: send}
}

// Create makes a group with one member. A device that was in another group leaves it.
func (m *Manager) Create(session, user, name string) Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leave(session)
	g := &group{id: newID(), name: name, state: idle, queue: newQueue(nil), changed: m.now(), now: m.now, send: m.send}
	g.place(0)
	m.groups[g.id], m.of[session] = g, g
	g.join(session, user)
	return g.info()
}

// Join adds a device to a group. Joining again sends the device everything once more.
func (m *Manager) Join(session, user, groupID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.groups[groupID]
	if g == nil {
		m.send(session, KindUpdate, update{GroupID: noGroup, Type: "GroupDoesNotExist", Data: ""})
		return
	}
	if m.of[session] != g {
		m.leave(session)
		m.of[session] = g
	}
	g.join(session, user)
}

// Leave takes a device out of its group.
func (m *Manager) Leave(session string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.leave(session) {
		m.notInGroup(session)
	}
}

// Drop is Leave for a device that is gone.
func (m *Manager) Drop(session string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leave(session)
}

func (m *Manager) leave(session string) bool {
	g := m.of[session]
	if g == nil {
		return false
	}
	delete(m.of, session)
	g.leave(g.member(session))
	if len(g.members) == 0 {
		delete(m.groups, g.id)
	}
	return true
}

func (m *Manager) notInGroup(session string) {
	m.send(session, KindUpdate, update{GroupID: noGroup, Type: "NotInGroup", Data: ""})
}

// Do runs a request in the group of a device.
func (m *Manager) Do(session string, r Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.of[session]
	if g == nil {
		m.notInGroup(session)
		return
	}
	r(g, g.member(session))
}

// List returns the groups by name.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Info{}
	for _, g := range m.groups {
		out = append(out, g.info())
	}
	slices.SortFunc(out, func(a, b Info) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out
}

// Group returns one group, and false when it is not there.
func (m *Manager) Group(id string) (Info, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g := m.groups[id]; g != nil {
		return g.info(), true
	}
	return Info{}, false
}
