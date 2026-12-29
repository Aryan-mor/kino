package intake

import (
	"context"
	"errors"

	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// Why a raw file is turned down, written after "Rejected" in its caption.
const (
	whyUnidentified = "unidentified"
	whyNoEpisode    = "no-episode" // a series is named, and no episode of it
	whyOtherFilm    = "other-film" // an id with no TMDB page is not the film the name says
)

// doubt says why the id of p cannot be signed as it stands. It is empty when nothing speaks
// against it.
func (s *Service) doubt(ctx context.Context, p naming.Parsed) (string, error) {
	if p.SeriesOnly {
		return whyNoEpisode, nil
	}
	if !p.UnlinkedID || p.Episode || s.Film == nil {
		return "", nil
	}
	film, err := s.Film(ctx, p.TMDBID)
	switch {
	case errors.Is(err, tmdb.ErrNotFound):
		return whyOtherFilm, nil
	case err != nil:
		return "", err
	case !sameFilm(p, film):
		return whyOtherFilm, nil
	}
	return "", nil
}

// sameFilm reports that a name and a film may be one. It takes a title and a year that both
// disagree to say no, and a name that lacks either says nothing.
func sameFilm(p naming.Parsed, film tmdb.Title) bool {
	if p.Year == 0 || naming.WeakTitle(p.Title) {
		return true
	}
	// Release dates differ by a year between countries.
	if d := p.Year - tmdb.Year(film.Date); d >= -1 && d <= 1 {
		return true
	}
	want := naming.Fold(p.Title)
	return want == naming.Fold(film.Name) || want == naming.Fold(film.Original)
}
