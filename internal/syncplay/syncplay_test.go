package syncplay

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const second = int64(time.Second / tick)

// room is a manager with a clock the test moves, and what every device was sent.
type room struct {
	*testing.T
	*Manager
	clock time.Time
	got   map[string][]string
	last  map[string]any
	id    string
}

var film, episode = Item{ID: "film", Ticks: 100 * second}, Item{ID: "episode", Ticks: 50 * second}

func newRoom(t *testing.T, others ...string) *room {
	r := &room{T: t, clock: time.Unix(1_700_000_000, 0), got: map[string][]string{}, last: map[string]any{}}
	r.Manager = New(func() time.Time { return r.clock }, func(session, kind string, data any) {
		word := ""
		switch d := data.(type) {
		case command:
			word = d.Command
		case update:
			word = d.Type
			if s, ok := d.Data.(stateUpdate); ok {
				word = string(s.State)
			}
		}
		r.got[session] = append(r.got[session], word)
		r.last[session+" "+word] = data
	})
	r.id = r.Create("ann", "Ann", "evening").ID
	for _, session := range others {
		r.Join(session, strings.ToUpper(session[:1])+session[1:], r.id)
	}
	r.clear()
	return r
}

func (r *room) clear() { r.got = map[string][]string{} }

func (r *room) pass(d time.Duration) { r.clock = r.clock.Add(d) }

// sent checks what a device was sent since the last check of anything.
func (r *room) sent(session, want string) {
	r.Helper()
	if got := strings.Join(r.got[session], " "); got != want {
		r.Errorf("%s was sent %q, want %q", session, got, want)
	}
}

func (r *room) state(want State) {
	r.Helper()
	if info, _ := r.Group(r.id); info.State != want {
		r.Errorf("the group is %s, want %s", info.State, want)
	}
}

func (r *room) entry(at int) string { return r.groups[r.id].queue.list[at].EntryID }

func (r *room) position() int64 { return r.groups[r.id].reached() }

func (r *room) report(position int64, isPlaying bool) Report {
	return Report{When: r.clock, Position: position, IsPlaying: isPlaying, EntryID: r.groups[r.id].playing()}
}

// ready reports every device at a position.
func (r *room) ready(position int64, sessions ...string) {
	for _, session := range sessions {
		r.Do(session, Ready(r.report(position, false)))
	}
}

// playingRoom starts the film with everybody and lets it run for ten seconds.
func playingRoom(t *testing.T, others ...string) *room {
	t.Helper()
	r := newRoom(t, others...)
	r.Do("ann", SetQueue([]Item{film, episode}, 0, 0))
	r.ready(0, append([]string{"ann"}, others...)...)
	r.state(playing)
	r.pass(time.Second + 10*time.Second) // the first one is the lead of a ping of 500 ms
	if got := r.position(); got != 10*second {
		t.Fatalf("reached %d after ten seconds", got/second)
	}
	r.clear()
	return r
}

func TestEverybodyStartsAtTheSameMoment(t *testing.T) {
	r := newRoom(t, "bob", "eve")
	r.Do("eve", Ping(800*time.Millisecond))
	r.Do("ann", SetQueue([]Item{film}, 0, 7*second))
	r.sent("bob", "PlayQueue")
	r.state(waiting)
	r.ready(7*second, "ann", "bob")
	r.state(waiting)
	r.ready(7*second, "eve")
	r.state(playing)
	for _, session := range []string{"ann", "bob", "eve"} {
		c := r.last[session+" Unpause"].(command)
		if c.When != Stamp(r.clock.Add(1600*time.Millisecond)) || c.Position != 7*second {
			t.Errorf("%s plays from %d at %s", session, c.Position/second, c.When)
		}
	}
}

func TestPauseAndSeek(t *testing.T) {
	r := playingRoom(t, "bob")
	r.Do("bob", Pause)
	r.sent("ann", "Pause Paused")
	if got := r.last["ann Pause"].(command).Position; got != 10*second {
		t.Errorf("paused at %d", got/second)
	}
	r.pass(time.Minute)
	r.clear()
	r.Do("ann", Seek(30*second))
	r.sent("bob", "Seek Waiting")
	r.ready(30*second, "ann", "bob")
	r.state(paused) // it was paused before
	r.Do("ann", Unpause)
	r.state(playing)

	r.clear()
	r.Do("ann", Seek(500*second))
	if got := r.last["bob Seek"].(command).Position; got != film.Ticks {
		t.Errorf("went %d seconds into a film of 100", got/second)
	}
	r.ready(film.Ticks, "ann", "bob")
	r.state(playing)
}

func TestOneBuffersAndTheOthersWait(t *testing.T) {
	r := playingRoom(t, "bob")
	r.Do("bob", Buffering(r.report(10*second, true)))
	r.sent("ann", "Pause Waiting")
	r.sent("bob", "Waiting")
	r.pass(5 * time.Second)
	r.clear()
	r.ready(10*second, "bob")
	r.sent("ann", "Unpause Playing")
	if got := r.last["ann Unpause"].(command).Position; got != 10*second {
		t.Errorf("went on at %d", got/second)
	}

	r.pass(time.Minute)
	r.Do("bob", Buffering(r.report(0, true)))
	r.Do("ann", Pause)
	at := r.position()
	r.pass(time.Minute)
	r.ready(at, "bob")
	r.state(paused)
	if r.position() != at {
		t.Errorf("the time spent waiting moved the film by %d s", (r.position()-at)/second)
	}
}

func TestPlayingWithoutSomebodyWhoLoads(t *testing.T) {
	r := playingRoom(t, "bob")
	r.Do("bob", Buffering(r.report(10*second, true)))
	r.Do("ann", Unpause)
	r.state(playing)
	r.Do("bob", Buffering(r.report(10*second, true)))
	r.state(playing)
}

func TestNobodyWaitsForAPassiveDevice(t *testing.T) {
	r := newRoom(t, "bob")
	r.Do("ann", SetQueue([]Item{film}, 0, 0))
	r.ready(0, "ann")
	r.state(waiting)
	r.Do("bob", IgnoreWait(true))
	r.state(playing)
}

func TestADeviceAtTheWrongPlaceIsSentToTheRightOne(t *testing.T) {
	r := newRoom(t, "bob")
	r.Do("ann", SetQueue([]Item{film}, 0, 20*second))
	r.clear()
	r.ready(0, "bob")
	r.sent("bob", "Seek Waiting")
	r.ready(20*second, "ann")
	r.state(waiting)
	r.ready(20*second, "bob")
	r.state(playing)
}

func TestReportsAboutAnOldEntryChangeNothing(t *testing.T) {
	r := playingRoom(t, "bob")
	old := r.report(100*second, true)
	r.Do("ann", Next(old.EntryID))
	r.ready(0, "ann", "bob")
	r.state(playing)
	r.clear()
	r.Do("bob", Buffering(old))
	r.state(playing)
	r.sent("bob", "PlayQueue")
	r.sent("ann", "")

	r.Do("ann", Seek(0))
	r.Do("bob", Ready(old))
	r.ready(0, "ann")
	r.state(waiting)
}

func TestTheEndOfAVideoIsHeardOnce(t *testing.T) {
	r := playingRoom(t, "bob", "eve")
	first := r.entry(0)
	for _, session := range []string{"ann", "bob", "eve"} {
		r.Do(session, Next(first))
	}
	if got := r.groups[r.id].queue.at; got != 1 {
		t.Errorf("at entry %d after one end", got)
	}
	r.sent("bob", "PlayQueue")

	r.Do("ann", SetRepeat(RepeatOne))
	r.ready(0, "ann", "bob", "eve")
	r.clear()
	for _, session := range []string{"ann", "bob", "eve"} {
		r.Do(session, Next(r.entry(1)))
	}
	r.sent("bob", "PlayQueue")
}

func TestJoiningAndLeavingWhileItPlays(t *testing.T) {
	r := playingRoom(t, "bob")
	r.Join("eve", "Eve", r.id)
	r.sent("eve", "GroupJoined PlayQueue")
	r.sent("ann", "UserJoined Pause")
	if got := r.last["eve PlayQueue"].(update).Data.(queueUpdate); got.StartPosition != 10*second || got.IsPlaying {
		t.Errorf("a late one starts at %+v", got)
	}
	r.clear()
	r.Leave("eve") // while the others wait for it
	r.sent("ann", "UserLeft Unpause Playing")
	r.sent("eve", "GroupLeft")

	r.clear()
	r.Join("bob", "Bob", r.id) // again, to get everything once more
	r.sent("bob", "GroupJoined PlayQueue")
	r.sent("ann", "Pause")
	if info, _ := r.Group(r.id); len(info.Participants) != 2 {
		t.Errorf("participants %v", info.Participants)
	}
	r.Drop("ann")
	r.Drop("bob")
	if left := r.List(); len(left) != 0 {
		t.Errorf("an empty group stays: %+v", left)
	}
}

func TestSessionsOutsideAGroup(t *testing.T) {
	r := newRoom(t)
	r.Do("eve", Pause)
	r.Join("eve", "Eve", "nothing")
	r.Leave("eve")
	r.sent("eve", "NotInGroup GroupDoesNotExist NotInGroup")
	other := r.Create("bob", "Bob", "other").ID
	r.Join("ann", "Ann", other)
	if list := r.List(); len(list) != 1 || list[0].ID != other {
		t.Errorf("groups %+v", list)
	}
}

func TestAnIdleGroup(t *testing.T) {
	r := newRoom(t, "bob")
	r.Do("ann", Unpause) // nothing to play
	r.Do("ann", Pause)
	r.Do("ann", Seek(5))
	r.sent("ann", "Stop Stop")
	r.sent("bob", "")
	r.Do("ann", Add([]Item{film, episode}, false))
	r.state(idle)
	r.Do("ann", Unpause)
	r.state(waiting)
	if r.groups[r.id].playing() != r.entry(0) {
		t.Error("the first entry is not current")
	}
	r.clear()
	r.Do("bob", Stop)
	r.sent("ann", "Stop")
	r.state(idle)
}

func TestTakingTheCurrentEntryOut(t *testing.T) {
	r := playingRoom(t, "bob")
	r.Do("ann", Remove([]string{r.entry(0)}))
	r.sent("bob", "PlayQueue")
	r.state(waiting)
	r.ready(0, "ann", "bob")
	r.state(playing)
	r.clear()
	r.Do("ann", Remove([]string{r.entry(0)}))
	r.sent("bob", "PlayQueue Stop")
	r.state(idle)
}

func TestQueueOrder(t *testing.T) {
	items := func(ids string) (out []Item) {
		for _, id := range ids {
			out = append(out, Item{ID: string(id)})
		}
		return out
	}
	show := func(q *queue) string {
		out := ""
		for i, e := range q.list {
			if i == q.at {
				out += "*"
			}
			out += e.ItemID
		}
		return out
	}
	q := newQueue(items("abc"))
	q.at = 1
	want := func(step, order string) {
		t.Helper()
		if got := show(&q); got != order {
			t.Errorf("%s: %s, want %s", step, got, order)
		}
	}
	q.add(items("x"), true)
	want("add next", "a*bxc")
	q.move(q.list[1].EntryID, 9)
	want("move", "axc*b")
	if q.step(1) {
		t.Error("there is something after the last entry")
	}
	q.repeat = RepeatAll
	q.step(1)
	want("wrap", "*axcb")
	q.step(-1)
	want("wrap back", "axc*b")
	q.shuffle(true)
	if q.at != 0 || q.current().ItemID != "b" || len(q.list) != 4 || q.mode() != Shuffle {
		t.Errorf("shuffled to %s", show(&q))
	}
	q.add(items("y"), true)
	q.shuffle(false)
	want("sorted again", "axc*by")
	q.remove([]string{q.list[0].EntryID, q.list[3].EntryID})
	want("remove", "x*cy")
	q.clear(true)
	want("clear the rest", "*c")
	q.clear(false)
	want("clear", "")
	q.add(items("z"), true)
	want("add to an empty one", "z")
}

// Nothing a device sends may break a group, in whatever order it comes.
func TestAnyOrderOfRequests(t *testing.T) {
	r := newRoom(t, "bob", "eve")
	sessions := []string{"ann", "bob", "eve"}
	ask := []func() Request{
		func() Request { return SetQueue([]Item{film, episode, film}, 1, 5) },
		func() Request { return Unpause }, func() Request { return Pause }, func() Request { return Stop },
		func() Request { return Seek(1 << 62) }, func() Request { return Seek(-5) },
		func() Request { return Next(r.groups[r.id].playing()) }, func() Request { return Previous(r.groups[r.id].playing()) },
		func() Request { return Remove([]string{r.groups[r.id].playing()}) }, func() Request { return Clear(false) },
		func() Request { return Clear(true) }, func() Request { return Add([]Item{film}, true) }, func() Request { return SetShuffle(true) },
		func() Request { return SetShuffle(false) }, func() Request { return SetRepeat(RepeatAll) },
		func() Request { return Ready(r.report(1<<62, true)) }, func() Request { return Ready(r.report(r.position(), false)) },
		func() Request { return Buffering(r.report(0, true)) }, func() Request { return IgnoreWait(true) }, func() Request { return IgnoreWait(false) },
		func() Request { return Move(r.groups[r.id].playing(), -3) },
	}
	seed := uint32(7)
	random := func(n int) int { seed = seed*1664525 + 1013904223; return int(seed>>8) % n }
	for i := range 20_000 {
		r.Do(sessions[random(3)], ask[random(len(ask))]())
		r.pass(time.Duration(random(3000)) * time.Millisecond)
		g := r.groups[r.id]
		if g.queue.at >= len(g.queue.list) || g.queue.at < -1 || (g.queue.sorted != nil && len(g.queue.sorted) != len(g.queue.list)) {
			t.Fatalf("step %d: at %d of %d", i, g.queue.at, len(g.queue.list))
		}
		if g.state == waiting && !slices.ContainsFunc(g.members, func(m *member) bool { return m.loading }) {
			t.Fatalf("step %d: the group waits for nobody", i)
		}
		if g.state != idle && g.queue.at < 0 {
			t.Fatalf("step %d: %s without an entry", i, g.state)
		}
	}
}
