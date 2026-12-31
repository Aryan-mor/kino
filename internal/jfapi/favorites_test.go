package jfapi

import (
	"net/http"
	"testing"
)

// mark sets the favorite of a title for a user and reads it back.
func (r *rig) mark(userID string, series bool, tmdb int, want bool) {
	r.Helper()
	if err := r.server.SetFavorite(r.Context(), userID, series, tmdb, want); err != nil {
		r.Fatal(err)
	}
	r.marked(userID, series, tmdb, want)
}

func (r *rig) marked(userID string, series bool, tmdb int, want bool) {
	r.Helper()
	got, err := r.server.Favorite(r.Context(), userID, series, tmdb)
	if err != nil || got != want {
		r.Fatalf("favorite of %d = %v, %v, want %v", tmdb, got, err, want)
	}
}

func (r *rig) account(name string) string {
	r.Helper()
	u, err := r.server.store.CreateUser(r.Context(), name, "password", false)
	if err != nil {
		r.Fatal(err)
	}
	return u.ID
}

func TestFavoriteOfATitleTheLibraryHas(t *testing.T) {
	r := newRig(t)
	ann, ben := r.account("ann"), r.account("ben")
	film := r.node(matrixHD).ID
	if err := r.server.store.UpdatePlayState(t.Context(), ann, []string{film}, func(p *PlayState) { p.PositionTicks, p.Played = 7, true }); err != nil {
		t.Fatal(err)
	}
	r.mark(ben, false, 603, true)

	r.mark(ann, false, 603, true)
	r.mark(ann, false, 603, false)

	r.marked(ben, false, 603, true)
	plays, err := r.server.store.PlayStates(t.Context(), ann)
	if err != nil || plays[film].PositionTicks != 7 || !plays[film].Played {
		t.Errorf("the watched state changed: %+v, %v", plays[film], err)
	}
}

func TestFavoriteWaitsForATitleToArrive(t *testing.T) {
	r := newRig(t)
	ann := r.account("ann")
	const absent = 999_999

	r.mark(ann, true, absent, true)
	_, series, err := r.server.Favorites(t.Context())
	if err != nil || !series[absent] {
		t.Errorf("a waiting series is not a favorite: %v, %v", series, err)
	}
	r.mark(ann, true, absent, false)

	// A mark that waited moves to the title, where an app can take it away.
	if err := r.server.store.addWaitingFavorite(t.Context(), ann, titleKey{false, 603}); err != nil {
		t.Fatal(err)
	}
	plays, err := r.server.playStates(t.Context(), ann)
	if err != nil || !plays[r.node(matrixHD).ID].Favorite {
		t.Fatalf("the waiting mark did not move: %+v, %v", plays, err)
	}
	if left, err := r.server.store.waitingFavorites(t.Context(), ann); err != nil || len(left) != 0 {
		t.Errorf("still waiting: %v, %v", left, err)
	}
}

func TestAnAppTakesAWaitingMarkAway(t *testing.T) {
	r := newRig(t)
	if err := r.store.addWaitingFavorite(t.Context(), r.user.ID, titleKey{false, 603}); err != nil {
		t.Fatal(err)
	}
	// Nothing was listed since the files arrived, so the mark still waits when the app removes it.
	for _, id := range []string{r.id(matrixHD), r.id(matrix4K)} {
		r.do(http.StatusOK, http.MethodDelete, "/userfavoriteitems/"+id, "")
	}
	r.marked(r.user.ID, false, 603, false)
}

func TestFavoriteOfASeriesIsNotThatOfAnEpisode(t *testing.T) {
	r := newRig(t)
	episode := r.node(showS1E1)
	tmdb := r.server.details.tmdbID(episode.series())
	if tmdb == 0 {
		t.Fatal("the series of the rig has no TMDB id")
	}
	r.do(http.StatusOK, http.MethodPost, "/userfavoriteitems/"+episode.ID, "")
	r.marked(r.user.ID, true, tmdb, false)

	r.mark(r.user.ID, true, tmdb, true)
	r.mark(r.user.ID, true, tmdb, false)
}
