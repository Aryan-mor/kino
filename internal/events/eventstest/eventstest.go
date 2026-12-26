// Package eventstest records events in tests.
package eventstest

import (
	"log/slog"
	"testing"

	"github.com/Aryan-mor/kino/internal/events"
)

const endMark events.Name = "end"

// Record returns a bus, and a function that lists what was published on it since the last call.
func Record(t *testing.T) (*events.Bus, func() []events.Event) {
	t.Helper()
	bus := events.New(slog.New(slog.DiscardHandler))
	seen := make(chan events.Event, 100)
	bus.Subscribe(t.Context(), func(e events.Event) { seen <- e })
	return bus, func() (out []events.Event) {
		bus.Publish(events.Event{Name: endMark})
		for e := range seen {
			if e.Name == endMark {
				return out
			}
			out = append(out, e)
		}
		return out
	}
}
