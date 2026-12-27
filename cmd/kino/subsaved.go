package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/seerr"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// favoriteTitles returns the TMDB ids of the films and series people marked in the media server.
type favoriteTitles func(ctx context.Context) (movies, series map[int]bool, err error)

// savedTitles is the media server's favorites and the Seerr watchlist, cached for a short time, and
// what people requested from Kino. A saved series covers every episode of that series.
type savedTitles struct {
	favorites favoriteTitles
	// requested is nil with an external Jellyfin, where requests go to Seerr.
	requested func(ctx context.Context, tmdb int, series bool) (bool, error)
	root      string
	log       *slog.Logger

	mu     sync.Mutex
	at     time.Time
	movies map[int]bool
	series map[int]bool
}

func (s *savedTitles) allows(ctx context.Context, m subtitles.Meta) bool {
	if s == nil || m.TMDB <= 0 {
		return false
	}
	series := m.Season > 0 || m.Episode > 0
	if s.requested != nil {
		asked, err := s.requested(ctx, m.TMDB, series)
		if err != nil && s.log != nil {
			s.log.Warn("cannot read the requests", "err", err)
		}
		if asked {
			return true
		}
	}
	if err := s.refresh(ctx); err != nil {
		if s.log != nil {
			s.log.Warn("saved titles", "err", err)
		}
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if series {
		return s.series[m.TMDB]
	}
	return s.movies[m.TMDB]
}

func (s *savedTitles) refresh(ctx context.Context) error {
	s.mu.Lock()
	if s.movies != nil && time.Since(s.at) < 2*time.Minute {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	movies := map[int]bool{}
	series := map[int]bool{}
	var favErr, watchErr error
	if s.favorites != nil {
		m, t, err := s.favorites(ctx)
		if err != nil {
			favErr = err
		} else {
			movies, series = m, t
		}
	}
	watch, err := seerr.WatchlistTitles(s.root)
	watchErr = err
	if err == nil {
		for _, t := range watch {
			if t.TMDB <= 0 {
				continue
			}
			if t.Series {
				series[t.TMDB] = true
			} else {
				movies[t.TMDB] = true
			}
		}
	}
	if favErr != nil && watchErr != nil {
		return favErr
	}
	s.mu.Lock()
	s.movies, s.series, s.at = movies, series, time.Now()
	s.mu.Unlock()
	return nil
}

// root is accepted so a test can point at a temp Seerr directory.
func savedRoot(dataDir string) string { return filepath.Join(dataDir, "seerr") }
