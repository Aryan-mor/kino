package intake

import (
	"context"
	"errors"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const radioactive = "The Good, the Bad & the Corny: Radioactive (2021)\n"

func rejectedFor(t *testing.T, w *world, id int) string {
	t.Helper()
	h, _ := sign.SplitHeader(caption(w, id))
	if h.Status != sign.StatusRejected || len(posts(w)) != 0 {
		t.Fatalf("not rejected: %q, %d signed posts", caption(w, id), len(posts(w)))
	}
	return h.Why
}

func onlyPost(t *testing.T, w *world) sign.Meta {
	t.Helper()
	all := posts(w)
	if len(all) != 1 {
		t.Fatalf("signed posts = %d", len(all))
	}
	meta, ok := sign.ParseCaption(all[0].File.Caption)
	if !ok {
		t.Fatalf("unsigned post %q", all[0].File.Caption)
	}
	return meta
}

func withFilm(svc *Service, film tmdb.Title, err error) {
	svc.Film = func(context.Context, int) (tmdb.Title, error) { return film, err }
}

func TestSeriesLinkWithoutEpisodeIsNotPublishedAsAFilm(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "chunk.mp4", radioactive+"https://www.themoviedb.org/tv/197890"))
	svc := newInstall(t, w, 11, newKey(t))
	passes(t, 3, svc)
	if why := rejectedFor(t, w, 10); why != "no-episode" {
		t.Fatalf("why = %q", why)
	}

	w.put(media.Message{
		ID: 11, Exists: true, ReplyTo: 10, Date: epoch,
		Text: "https://www.themoviedb.org/tv/197890/season/1/episode/8",
	})
	if err := svc.Cat.SetStateValue(context.Background(), "forum.cursor", "12"); err != nil {
		t.Fatal(err)
	}
	passes(t, 3, svc)
	if meta := onlyPost(t, w); meta.Kind != "e" || meta.TMDB != 197890 || meta.Season != 1 || meta.Episode != 8 {
		t.Fatalf("meta = %+v", meta)
	}
}

func TestBareIDOfAnotherFilmIsHeld(t *testing.T) {
	other := tmdb.Title{Name: "Another Film", Original: "Another Film", Date: "2009-05-01"}
	for name, lookup := range map[string]error{"another film": nil, "no film": tmdb.ErrNotFound} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.put(film(10, 1000, "chunk.mp4", radioactive+"tmdb 197890"))
			svc := newInstall(t, w, 11, newKey(t))
			withFilm(svc, other, lookup)
			passes(t, 3, svc)
			if why := rejectedFor(t, w, 10); why != "other-film" {
				t.Fatalf("why = %q", why)
			}
		})
	}
}

func TestHashtagOfAnotherFilmIsHeld(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "chunk.mp4", radioactive+"#tm_m_197890"))
	svc := newInstall(t, w, 11, newKey(t))
	withFilm(svc, tmdb.Title{Name: "Another Film", Date: "2009-05-01"}, nil)
	passes(t, 3, svc)
	if why := rejectedFor(t, w, 10); why != "other-film" {
		t.Fatalf("why = %q", why)
	}
}

func TestBareIDThatFitsIsPublished(t *testing.T) {
	for name, c := range map[string]struct {
		note string
		film tmdb.Title
	}{
		"same title":    {"Dune (2021)\ntmdb 603", tmdb.Title{Name: "Dune", Date: "1984-12-14"}},
		"same year":     {"Another Name (2021)\ntmdb 603", tmdb.Title{Name: "Dune", Date: "2022-01-01"}},
		"nothing to go": {"tmdb 603", tmdb.Title{Name: "Dune", Date: "2021-10-22"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.put(film(10, 1000, "clip.mkv", c.note))
			svc := newInstall(t, w, 11, newKey(t))
			withFilm(svc, c.film, nil)
			passes(t, 3, svc)
			if meta := onlyPost(t, w); meta.Kind != "m" || meta.TMDB != 603 {
				t.Fatalf("meta = %+v", meta)
			}
		})
	}
}

func TestFailedFilmLookupLeavesTheFileForLater(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "clip.mkv", "Dune (2021)\ntmdb 603"))
	svc := newInstall(t, w, 11, newKey(t))
	withFilm(svc, tmdb.Title{}, errors.New("tmdb is down"))
	// The pass reports the failure, which is the point.
	_ = svc.Pass(context.Background())
	if h, _ := sign.SplitHeader(caption(w, 10)); h.Status == sign.StatusRejected || len(posts(w)) != 0 {
		t.Fatalf("caption = %q", caption(w, 10))
	}
}

func TestFailedFilmLookupsDoNotStarveOlderFiles(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "old.mkv", "Dune (2021)\nhttps://www.themoviedb.org/movie/438631"))
	for i := 1; i <= maxPerPass; i++ {
		w.put(film(10+i, int64(1000+i), "clip.mkv", "Dune (2021)\ntmdb 603"))
	}
	svc := newInstall(t, w, 11, newKey(t))
	withFilm(svc, tmdb.Title{}, errors.New("tmdb is down"))
	passes(t, 6, svc)
	if meta := onlyPost(t, w); meta.TMDB != 438631 {
		t.Fatalf("meta = %+v", meta)
	}
}

func TestSpecialsLinkIsPublishedAsAnEpisode(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "chunk.mp4", radioactive+"https://www.themoviedb.org/tv/197890/season/0/episode/3"))
	svc := newInstall(t, w, 11, newKey(t))
	passes(t, 3, svc)
	if meta := onlyPost(t, w); meta.Kind != "e" || meta.TMDB != 197890 || meta.Season != 0 || meta.Episode != 3 {
		t.Fatalf("meta = %+v", meta)
	}
}
