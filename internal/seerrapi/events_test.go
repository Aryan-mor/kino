package seerrapi

import (
	"net/http"
	"testing"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/events/eventstest"
)

func TestAnApprovedRequestIsAnnouncedOnce(t *testing.T) {
	r := newRig(t, true)
	bus, published := eventstest.Record(t)
	r.service.o.Events = bus
	wantOne := func(when string) {
		t.Helper()
		got := published()
		if len(got) != 1 || got[0].Name != events.RequestApproved || got[0].TMDB != inception || got[0].Series || got[0].Title == "" {
			t.Errorf("%s: announced %+v", when, got)
		}
	}
	wantNone := func(when string) {
		t.Helper()
		if got := published(); len(got) != 0 {
			t.Errorf("%s: announced %+v", when, got)
		}
	}
	ask := NewRequest{Type: Movie, TMDB: inception, UserID: "guest"}
	create := func(n NewRequest) Request {
		t.Helper()
		made, err := r.service.Create(t.Context(), n)
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	r.anonymous().do(http.StatusOK, http.MethodPost, "/panel/requests/approval", `{"required":true}`, nil)
	made := create(ask)
	wantNone("while it waits")
	for range 2 {
		if _, err := r.service.Decide(t.Context(), made.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	wantOne("approved twice")
	create(ask)
	if _, err := r.service.Again(t.Context(), made.ID, "guest"); err != nil {
		t.Fatal(err)
	}
	wantNone("asked for again")

	if err := r.service.store.requireApproval(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := r.service.store.delete(t.Context(), made.ID); err != nil {
		t.Fatal(err)
	}
	create(ask)
	wantOne("without approval")
}
