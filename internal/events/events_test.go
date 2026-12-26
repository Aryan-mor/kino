package events

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestASlowSubscriberHoldsNobodyUp(t *testing.T) {
	bus := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	release := make(chan struct{})
	defer close(release)
	bus.Subscribe(t.Context(), func(Event) { <-release })
	got := make(chan int, 3)
	bus.Subscribe(t.Context(), func(e Event) { got <- e.TMDB })

	published := make(chan struct{})
	go func() {
		defer close(published)
		for id := range 3 {
			bus.Publish(Event{Name: RequestApproved, TMDB: id})
			if first := <-got; first != id {
				t.Errorf("got %d, want %d", first, id)
			}
		}
		for range 2 * waiting {
			(*Bus)(nil).Publish(Event{})
		}
	}()
	select {
	case <-published:
	case <-time.After(5 * time.Second):
		t.Fatal("publishing waits for a slow subscriber")
	}
}

func TestAFullSubscriberMissesEventsInsteadOfBlocking(t *testing.T) {
	bus := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	release := make(chan struct{})
	defer close(release)
	bus.Subscribe(t.Context(), func(Event) { <-release })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2 * waiting {
			bus.Publish(Event{Name: FileAdded})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a full subscriber blocks the publisher")
	}
}
