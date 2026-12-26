package syncplay

import (
	"crypto/rand"
	"encoding/hex"
	mathrand "math/rand/v2"
	"slices"
)

// Repeat and shuffle modes, as Jellyfin names them.
const (
	RepeatNone = "RepeatNone"
	RepeatOne  = "RepeatOne"
	RepeatAll  = "RepeatAll"
	Sorted     = "Sorted"
	Shuffle    = "Shuffle"
)

// Item is a video of the library. Ticks is zero when its length is not known.
type Item struct {
	ID    string
	Ticks int64
}

// entry is one place in a queue. The same item can be there twice.
type entry struct {
	ItemID  string `json:"ItemId"`
	EntryID string `json:"PlaylistItemId"`
	ticks   int64
}

// queue is what a group plays. At is the index of the current entry, or -1.
type queue struct {
	list []entry
	at   int
	// sorted is the order to go back to while the list is shuffled, and nil otherwise.
	sorted []entry
	repeat string
}

func newQueue(items []Item) queue { return queue{list: entries(items), at: -1, repeat: RepeatNone} }

func entries(items []Item) []entry {
	out := make([]entry, len(items))
	for i, item := range items {
		out[i] = entry{ItemID: item.ID, EntryID: newID(), ticks: item.Ticks}
	}
	return out
}

func newID() string {
	raw := make([]byte, 16)
	// crypto/rand never returns an error.
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func index(list []entry, id string) int {
	return slices.IndexFunc(list, func(e entry) bool { return e.EntryID == id })
}

func without(list []entry, ids []string) []entry {
	return slices.DeleteFunc(list, func(e entry) bool { return slices.Contains(ids, e.EntryID) })
}

// current is the zero entry when nothing is selected.
func (q *queue) current() entry {
	if q.at < 0 {
		return entry{}
	}
	return q.list[q.at]
}

func (q *queue) mode() string {
	if q.sorted != nil {
		return Shuffle
	}
	return Sorted
}

func (q *queue) add(items []Item, next bool) {
	fresh := entries(items)
	if !next {
		q.list = append(q.list, fresh...)
		if q.sorted != nil {
			q.sorted = append(q.sorted, fresh...)
		}
		return
	}
	if q.sorted != nil {
		q.sorted = slices.Insert(q.sorted, index(q.sorted, q.current().EntryID)+1, fresh...)
	}
	q.list = slices.Insert(q.list, q.at+1, fresh...)
}

// remove reports whether the current entry went. The one before it is then current, as in Jellyfin.
func (q *queue) remove(ids []string) bool {
	now := q.current()
	before := len(without(slices.Clone(q.list[:max(q.at, 0)]), ids))
	q.list = without(q.list, ids)
	if q.sorted != nil {
		q.sorted = without(q.sorted, ids)
	}
	if now.EntryID == "" {
		return false
	}
	if at := index(q.list, now.EntryID); at >= 0 {
		q.at = at
		return false
	}
	q.at = min(max(before-1, 0), len(q.list)-1)
	return true
}

// clear empties the queue, except for the current entry when keep is set.
func (q *queue) clear(keep bool) {
	list := []entry{}
	if now := q.current(); keep && now.EntryID != "" {
		list = append(list, now)
	}
	q.at = len(list) - 1
	if q.sorted != nil {
		q.sorted = slices.Clone(list)
	}
	q.list = list
}

func (q *queue) move(id string, to int) bool {
	from := index(q.list, id)
	if from < 0 {
		return false
	}
	now, moved := q.current(), q.list[from]
	q.list = slices.Delete(q.list, from, from+1)
	q.list = slices.Insert(q.list, min(max(to, 0), len(q.list)), moved)
	q.at = index(q.list, now.EntryID)
	return true
}

// shuffle mixes the list. The current entry goes to the front, so everything else is still to come.
func (q *queue) shuffle(on bool) {
	now := q.current()
	if !on {
		if q.sorted != nil {
			q.list, q.sorted = q.sorted, nil
			q.at = index(q.list, now.EntryID)
		}
		return
	}
	if q.sorted == nil {
		q.sorted = slices.Clone(q.list)
	}
	mathrand.Shuffle(len(q.list), func(i, j int) { q.list[i], q.list[j] = q.list[j], q.list[i] })
	if at := index(q.list, now.EntryID); at >= 0 {
		q.list[0], q.list[at] = q.list[at], q.list[0]
		q.at = 0
	}
}

// step moves to the next entry, or to the previous one with by = -1. It returns false at the end.
func (q *queue) step(by int) bool {
	if len(q.list) == 0 || q.at < 0 {
		return false
	}
	if q.repeat == RepeatOne {
		return true
	}
	to := q.at + by
	if q.repeat == RepeatAll {
		to = (to + len(q.list)) % len(q.list)
	}
	if to < 0 || to >= len(q.list) {
		return false
	}
	q.at = to
	return true
}
