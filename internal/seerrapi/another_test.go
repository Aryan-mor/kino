package seerrapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
)

const askForAnother = "/panel/movies/603/another"

func (r *rig) theMatrix() Request {
	r.Helper()
	requests, err := r.service.Requests(r.Context())
	if err != nil || len(requests) != 1 {
		r.Fatalf("requests %+v, %v", requests, err)
	}
	return requests[0]
}

// addAnother puts a second file of The Matrix into the library.
func (r *rig) addAnother() {
	r.Helper()
	r.files++
	err := r.cat.Put(r.Context(), media.File{
		MessageID: r.files, ChannelID: 7, DocID: int64(r.files), Size: 20, FileName: "other.mkv",
		RelPath: "Movies/The Matrix (1999) [tmdbid-603]/The Matrix (1999) - other.strm", Date: time.Unix(1_700_000_000, 0),
	})
	if err != nil {
		r.Fatal(err)
	}
}

func TestAnotherFileIsSearchedUntilOneArrives(t *testing.T) {
	r := newRig(t, true)
	r.anonymous().do(http.StatusOK, http.MethodPost, askForAnother, "", nil)

	for range 2 {
		got := r.theMatrix()
		if got.Status != Pending || len(got.Another) != 1 || got.Gone {
			t.Fatalf("while nothing new is there: %+v", got)
		}
	}
	if open, err := r.service.Open(r.Context()); err != nil || len(open) != 1 || len(open[0].Another) != 1 {
		t.Fatalf("open %+v, %v", open, err)
	}
	// An app that asks for the film once more does not end the search.
	if _, err := r.service.Create(r.Context(), NewRequest{Type: Movie, TMDB: matrix, Admin: true}); err != nil {
		t.Fatal(err)
	}
	if got := r.theMatrix(); got.Status == Available {
		t.Fatalf("asked once more: %+v", got)
	}

	r.addAnother()

	if got := r.theMatrix(); got.Status != Available || got.Another != nil {
		t.Fatalf("after the new file: %+v", got)
	}
}

func TestAnotherFileOfAFilmTheLibraryLacksIsAnOrdinaryRequest(t *testing.T) {
	r := newRig(t, true)

	got, err := r.service.Another(r.Context(), inception, "")

	if err != nil || got.Status != Pending || got.Another != nil {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestDeletingARequestEndsTheSearchForAnotherFile(t *testing.T) {
	r := newRig(t, true)
	got, err := r.service.Another(r.Context(), matrix, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.service.store.delete(r.Context(), got.ID); err != nil {
		t.Fatal(err)
	}

	again, err := r.service.Create(r.Context(), NewRequest{Type: Movie, TMDB: matrix, Admin: true})

	if err != nil || again.Status != Available || r.theMatrix().Another != nil {
		t.Fatalf("%+v, %v", again, err)
	}
}
