package seerrapi

import (
	"net/http"
	"slices"
	"testing"
)

func TestPanelListsTheEpisodesASeasonLacks(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2025-01-01", "2025-02-01", "2025-03-01", "2099-01-01", ""})
	f.arrives(1, 2)
	var got struct{ Items []missingView }
	f.anonymous().get("/panel/shows/700/seasons/1", &got)
	want := []missingView{{Number: 1, Aired: true}, {Number: 3, Aired: true}, {Number: 4}, {Number: 5}}
	if !slices.Equal(got.Items, want) {
		t.Errorf("items = %+v, want %+v", got.Items, want)
	}
	f.anonymous().do(http.StatusNotFound, http.MethodGet, "/panel/shows/700/seasons/9", "", nil)
	// TMDB lists no specials here, which is not a fault.
	f.anonymous().get("/panel/shows/700/seasons/0", &got)
	if len(got.Items) != 0 {
		t.Errorf("specials = %+v", got.Items)
	}
}

// A file numbered on from the season before leaves nothing to call missing.
func TestAnAiredEpisodeUnderAnotherNumberIsNotListed(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2025-01-01"})
	f.arrives(1, 13)
	var got struct{ Items []missingView }
	f.anonymous().get("/panel/shows/700/seasons/1", &got)
	if len(got.Items) != 0 {
		t.Errorf("items = %+v", got.Items)
	}
}
