package syncplay

import (
	"slices"
	"time"
)

const (
	// defaultPing is assumed until an app measured its own.
	defaultPing = 500 * time.Millisecond
	// maxPing bounds what one app can hold the others up with.
	maxPing = 5 * time.Second
	// minLead is the least time between a command to play and the moment it is for.
	minLead = 500 * time.Millisecond
	// maxDrift is how far an app may be from the position of the group and still count as ready.
	maxDrift = 500 * time.Millisecond
	// maxClockError is the most that a time an app reports may differ from the time here.
	maxClockError = 2 * time.Second

	tick = 100 * time.Nanosecond
	// maxPosition keeps a wrong position from being too large to calculate with.
	maxPosition = int64(1000 * time.Hour / tick)
)

// member is one device in a group.
type member struct {
	session, name string
	ping          time.Duration
	// loading is a device that is not ready to play yet.
	loading bool
	// passive is a device nobody waits for.
	passive bool
}

// group is what its members watch together.
type group struct {
	id, name string
	state    State
	members  []*member
	queue    queue
	changed  time.Time
	// position is where the group was at the time since. While it plays, the time since then counts on
	// top. since is in the future when a command to play was just sent.
	position int64
	since    time.Time
	// resume says whether a group that waits goes on playing after that.
	resume bool
	// forced is set when somebody pressed play instead of waiting. Devices that load do not stop the
	// others then.
	forced bool

	now  func() time.Time
	send func(session, kind string, data any)
}

func (g *group) member(session string) *member {
	if i := slices.IndexFunc(g.members, func(m *member) bool { return m.session == session }); i >= 0 {
		return g.members[i]
	}
	return nil
}

func (g *group) info() Info {
	names := []string{}
	for _, m := range g.members {
		if !slices.Contains(names, m.name) {
			names = append(names, m.name)
		}
	}
	return Info{ID: g.id, Name: g.name, State: g.state, Participants: names, UpdatedAt: Stamp(g.now())}
}

// Sending. A nil member means everybody.

func (g *group) tell(to *member, kind string, data any) {
	for _, m := range g.members {
		if to == nil || m == to {
			g.send(m.session, kind, data)
		}
	}
}

func (g *group) update(to *member, kind string, data any) {
	g.tell(to, KindUpdate, update{GroupID: g.id, Type: kind, Data: data})
}

func (g *group) sendState(reason string) {
	g.update(nil, "StateUpdate", stateUpdate{State: g.state, Reason: reason})
}

func (g *group) sendQueue(to *member, reason string) {
	list := g.queue.list
	if list == nil {
		list = []entry{}
	}
	g.update(to, "PlayQueue", queueUpdate{
		Reason: reason, LastUpdate: Stamp(g.changed), Playlist: slices.Clone(list), PlayingIndex: g.queue.at,
		StartPosition: g.reached(), IsPlaying: g.state == playing, ShuffleMode: g.queue.mode(), RepeatMode: g.queue.repeat,
	})
}

func (g *group) command(name string, when time.Time) command {
	return command{
		GroupID: g.id, EntryID: g.playing(), When: Stamp(when), Command: name, Position: g.position, Emitted: Stamp(g.now()),
	}
}

func (g *group) order(to *member, name string) { g.tell(to, KindCommand, g.command(name, g.since)) }

// playing is the id of the current entry.
func (g *group) playing() string {
	if id := g.queue.current().EntryID; id != "" {
		return id
	}
	return noGroup
}

// Position.

func (g *group) clamp(ticks int64) int64 {
	ticks = min(max(ticks, 0), maxPosition)
	if length := g.queue.current().ticks; length > 0 {
		ticks = min(ticks, length)
	}
	return ticks
}

// reached is where the group is now.
func (g *group) reached() int64 {
	if g.state != playing {
		return g.position
	}
	return g.clamp(g.position + int64(max(g.now().Sub(g.since), 0)/tick))
}

func (g *group) place(position int64) { g.position, g.since = position, g.now() }

// lead is how long a command to play needs to reach everybody, there and back.
func (g *group) lead() time.Duration {
	slowest := time.Duration(0)
	for _, m := range g.members {
		slowest = max(slowest, m.ping)
	}
	return max(2*slowest, minLead)
}

// States.

// wait stops the clock until everybody is ready. A group that waits already keeps what it planned.
func (g *group) wait() {
	if g.state == waiting {
		return
	}
	g.resume = g.state == playing
	g.place(g.reached())
	g.state = waiting
}

// load has everybody open the current entry, and play when all are ready.
func (g *group) load(reason string) {
	g.changed = g.now()
	g.state, g.resume = waiting, true
	g.sendQueue(nil, reason)
	g.everybodyLoads()
}

func (g *group) everybodyLoads() {
	for _, m := range g.members {
		m.loading = true
	}
}

func (g *group) held() bool {
	return slices.ContainsFunc(g.members, func(m *member) bool { return m.loading && !m.passive })
}

func (g *group) play(reason string) {
	g.state, g.forced = playing, false
	g.since = g.now().Add(g.lead())
	g.order(nil, "Unpause")
	g.sendState(reason)
}

func (g *group) pauseAll(reason string) {
	g.place(g.reached())
	g.state = paused
	g.order(nil, "Pause")
	g.sendState(reason)
}

// proceed ends the waiting once nobody holds it up.
func (g *group) proceed(reason string) {
	if g.state != waiting || g.held() {
		return
	}
	if g.resume {
		g.play(reason)
	} else {
		g.pauseAll(reason)
	}
}

func (g *group) halt() {
	g.place(g.reached())
	g.state = idle
	g.order(nil, "Stop")
}

// repeat sends a device the command that the group last got, because the device seems to have missed it.
func (g *group) repeat(m *member) {
	g.order(m, map[State]string{idle: "Stop", paused: "Pause", playing: "Unpause"}[g.state])
}

// Members.

func (g *group) join(session, name string) {
	m := g.member(session)
	back := m != nil
	if !back {
		m = &member{session: session, name: name, ping: defaultPing}
		g.members = append(g.members, m)
	}
	g.update(m, "GroupJoined", g.info())
	for _, other := range g.members {
		if other != m && !back {
			g.update(other, "UserJoined", name)
		}
	}
	if g.state == idle {
		g.order(m, "Stop")
		return
	}
	g.wait()
	g.sendQueue(m, "NewPlaylist")
	m.loading = true
	g.pauseReady()
}

// pauseReady stops everybody who is not loading.
func (g *group) pauseReady() {
	for _, m := range g.members {
		if !m.loading {
			g.order(m, "Pause")
		}
	}
}

func (g *group) leave(m *member) {
	g.members = slices.DeleteFunc(g.members, func(o *member) bool { return o == m })
	g.send(m.session, KindUpdate, update{GroupID: g.id, Type: "GroupLeft", Data: g.id})
	g.update(nil, "UserLeft", m.name)
	g.proceed("Ready")
}
