// Package events tells the parts of the service what happened in the others. Nothing is stored: open
// work is found in the catalog, so an event that is missed costs no work.
package events

import (
	"context"
	"log/slog"
	"sync"

	"github.com/Aryan-mor/kino/internal/media"
)

// Name says what happened.
type Name string

const (
	// FileAdded is a file that entered the library.
	FileAdded Name = "file.added"
	// SubtitleMissing is a file for which no subtitle was found.
	SubtitleMissing Name = "subtitle.missing"
	// PlaybackFinished is an item somebody watched to its end for the first time.
	PlaybackFinished Name = "playback.finished"
	// RequestApproved is a requested title that may be searched, also when it needed no approval.
	RequestApproved Name = "request.approved"
)

// waiting is how many events a subscriber may be behind.
const waiting = 256

// Event is one thing that happened. Which fields are set depends on the name.
type Event struct {
	Name Name
	// File is set for FileAdded, SubtitleMissing and PlaybackFinished.
	File media.File
	// UserID is who watched or asked.
	UserID string
	// TMDB, Series and Title name what was requested.
	TMDB   int
	Series bool
	Title  string
}

// Bus passes events on. A nil Bus drops them, so a part works the same without one.
type Bus struct {
	log  *slog.Logger
	mu   sync.RWMutex
	subs map[chan Event]struct{}
}

// New returns a Bus without subscribers.
func New(log *slog.Logger) *Bus { return &Bus{log: log, subs: map[chan Event]struct{}{}} }

// Publish hands an event to every subscriber and never waits for one. A subscriber that is too far
// behind misses it.
func (b *Bus) Publish(e Event) {
	if b == nil {
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for sub := range b.subs {
		select {
		case sub <- e:
		default:
			b.log.Warn("a subscriber is too slow and misses an event", "event", e.Name)
		}
	}
}

// Subscribe calls handle for every event from now on, one at a time and in order, until ctx ends.
func (b *Bus) Subscribe(ctx context.Context, handle func(Event)) {
	sub := make(chan Event, waiting)
	b.mu.Lock()
	b.subs[sub] = struct{}{}
	b.mu.Unlock()
	go func() {
		defer func() {
			b.mu.Lock()
			delete(b.subs, sub)
			b.mu.Unlock()
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-sub:
				handle(e)
			}
		}
	}()
}
