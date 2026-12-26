package syncplay

import (
	"slices"
	"time"
)

// Request is something a member asks of its group.
type Request func(g *group, m *member)

// Report is what a device says about its player.
type Report struct {
	When      time.Time
	Position  int64
	IsPlaying bool
	EntryID   string
}

// SetQueue replaces the queue and plays the item at an index.
func SetQueue(items []Item, at int, position int64) Request {
	return func(g *group, _ *member) {
		if at < 0 || at >= len(items) {
			return
		}
		g.queue = newQueue(items)
		g.queue.at = at
		g.place(g.clamp(position))
		g.load("NewPlaylist")
	}
}

// Select plays an entry of the queue from its start.
func Select(id string) Request {
	return func(g *group, _ *member) {
		if at := index(g.queue.list, id); at >= 0 {
			g.queue.at = at
			g.place(0)
			g.load("SetCurrentItem")
		}
	}
}

// Add puts items at the end of the queue, or after the current one.
func Add(items []Item, next bool) Request {
	return func(g *group, _ *member) {
		g.queue.add(items, next)
		reason := "Queue"
		if next {
			reason = "QueueNext"
		}
		g.queueChanged(reason)
	}
}

// Remove takes entries out of the queue.
func Remove(ids []string) Request {
	return func(g *group, _ *member) { g.removed(g.queue.remove(ids)) }
}

// Clear empties the queue. The current entry stays, unless everything is to go.
func Clear(everything bool) Request {
	return func(g *group, _ *member) {
		g.queue.clear(!everything)
		g.removed(everything)
	}
}

// removed tells about a shorter queue. current says that the current entry went.
func (g *group) removed(current bool) {
	if !current || g.state == idle {
		g.queueChanged("RemoveItems")
		return
	}
	resume := g.state == playing || g.state == waiting && g.resume
	g.place(0)
	if g.queue.at < 0 {
		g.queueChanged("RemoveItems")
		g.halt()
		return
	}
	g.load("RemoveItems")
	g.resume = resume
}

// Move puts an entry at another index.
func Move(id string, to int) Request {
	return func(g *group, _ *member) {
		if g.queue.move(id, to) {
			g.queueChanged("MoveItem")
		}
	}
}

// SetRepeat changes the repeat mode.
func SetRepeat(mode string) Request {
	return func(g *group, _ *member) {
		g.queue.repeat = mode
		g.queueChanged("RepeatMode")
	}
}

// SetShuffle mixes the queue or puts it back in order.
func SetShuffle(on bool) Request {
	return func(g *group, _ *member) {
		g.queue.shuffle(on)
		g.queueChanged("ShuffleMode")
	}
}

func (g *group) queueChanged(reason string) {
	g.changed = g.now()
	g.sendQueue(nil, reason)
}

// Next plays the entry after id. A device that is behind asks for one that is not current any more,
// and several ask at once when a video ends, so only the first is heard.
func Next(id string) Request { return step(id, 1, "NextItem") }

// Previous plays the entry before id.
func Previous(id string) Request { return step(id, -1, "PreviousItem") }

func step(id string, by int, reason string) Request {
	return func(g *group, m *member) {
		// With one video on repeat the id stays the same. A device that did not start it again yet asks
		// because of the end that another one already told about.
		if g.queue.repeat == RepeatOne && m.loading {
			return
		}
		if id == g.playing() && g.queue.step(by) {
			g.place(0)
			g.load(reason)
		}
	}
}

// Unpause plays. While the group waits for somebody, a second one plays without them.
func Unpause(g *group, m *member) {
	switch g.state {
	case idle:
		if len(g.queue.list) == 0 {
			return
		}
		g.queue.at = max(g.queue.at, 0)
		g.place(0)
		g.load("NewPlaylist")
	case paused:
		g.play("Unpause")
	case playing:
		g.repeat(m)
	case waiting:
		if !g.resume {
			g.resume = true
			g.sendState("Unpause")
			return
		}
		for _, other := range g.members {
			other.loading = false
		}
		g.play("Unpause")
		g.forced = true
	}
}

// Pause pauses, or has a group that waits stay paused after that.
func Pause(g *group, m *member) {
	switch g.state {
	case playing:
		g.pauseAll("Pause")
	case waiting:
		g.resume = false
		g.sendState("Pause")
	default:
		g.repeat(m)
	}
}

// Stop ends the playback. The queue stays.
func Stop(g *group, m *member) {
	if g.state == idle {
		g.repeat(m)
		return
	}
	g.halt()
}

// Seek goes to a position and waits until everybody is there.
func Seek(position int64) Request {
	return func(g *group, m *member) {
		if g.state == idle {
			g.repeat(m)
			return
		}
		g.wait()
		g.place(g.clamp(position))
		g.order(nil, "Seek")
		g.everybodyLoads()
		g.sendState("Seek")
	}
}

// Buffering reports a player that cannot go on. The others wait for it.
func Buffering(r Report) Request {
	return func(g *group, m *member) {
		switch {
		case g.state == idle:
			g.repeat(m)
			return
		case g.outdated(m, r), g.state == playing && g.forced:
			return
		}
		before := g.state
		g.wait()
		m.loading = true
		if before == playing {
			g.pauseReady()
		} else if !g.resume {
			g.order(m, "Pause")
		}
		g.sendState("Buffer")
	}
}

// Ready reports a player that can go on.
func Ready(r Report) Request {
	return func(g *group, m *member) {
		if g.state != waiting {
			g.repeat(m)
			return
		}
		if g.outdated(m, r) {
			return
		}
		behind := g.behind(r)
		if !(r.IsPlaying && g.resume) && behind.Abs() > maxDrift {
			m.loading = true
			g.order(m, "Seek")
			g.sendState("Ready")
			return
		}
		m.loading = false
		switch {
		case g.held():
			if g.resume {
				g.tell(m, KindCommand, g.command("Pause", g.now().Add(behind)))
			}
		case g.resume && behind > g.lead():
			g.catchUp(m, r, behind)
		default:
			g.proceed("Ready")
		}
	}
}

// catchUp lets the others go on when this device, which plays already, reaches them.
func (g *group) catchUp(m *member, r Report, behind time.Duration) {
	g.state, g.forced = playing, false
	g.since = g.now().Add(behind)
	for _, other := range g.members {
		if other != m || !r.IsPlaying {
			g.order(other, "Unpause")
		}
	}
	g.sendState("Ready")
}

// behind is how much later than the group a device is.
func (g *group) behind(r Report) time.Duration {
	at := time.Duration(g.clamp(r.Position)) * tick
	if late := g.now().Sub(r.When); r.IsPlaying && g.resume && late.Abs() <= maxClockError {
		at += late
	}
	return time.Duration(g.position)*tick - at
}

// outdated answers a report about an entry that is not current any more with what is.
func (g *group) outdated(m *member, r Report) bool {
	if r.EntryID == g.playing() {
		return false
	}
	g.sendQueue(m, "SetCurrentItem")
	return true
}

// Ping tells how long a message takes to a device.
func Ping(d time.Duration) Request {
	return func(_ *group, m *member) { m.ping = min(max(d, 0), maxPing) }
}

// IgnoreWait says that nobody has to wait for this device.
func IgnoreWait(on bool) Request {
	return func(g *group, m *member) {
		m.passive = on
		g.proceed("IgnoreWait")
	}
}

// ValidRepeat tells whether a mode is one of Jellyfin's.
func ValidRepeat(mode string) bool {
	return slices.Contains([]string{RepeatNone, RepeatOne, RepeatAll}, mode)
}
