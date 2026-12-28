package jfapi

import (
	"context"
	"errors"

	"github.com/Aryan-mor/kino/internal/media"
)

// ErrNoCopy is an id that names no file of the library.
var ErrNoCopy = errors.New("no such file in the library")

// Copy is one file of a film or of an episode, with the languages it holds.
type Copy struct {
	ID   string
	File media.File
	// Season and Episode are zero for a film.
	Season, Episode int
	// Seconds is the running time, or zero when nobody knows it.
	Seconds int
	// Audio and Inside are the tracks in the file, as three-letter codes. Beside are the subtitles
	// kept next to it, which are only looked up for a film.
	Audio, Inside, Beside []string
}

// Copies lists the files of the film or series with this TMDB id, episodes in viewing order.
func (s *Server) Copies(ctx context.Context, series bool, tmdb int) ([]Copy, error) {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	kind := kindMovie
	if series {
		kind = kindSeries
	}
	var out []Copy
	for _, view := range snap.views {
		for _, title := range view.Children {
			if title.Kind != kind || s.details.tmdbID(title) != tmdb {
				continue
			}
			for _, leaf := range title.leaves() {
				for _, v := range leaf.Files {
					// A long series has too many subtitle files beside it to read them all here.
					one, err := s.describe(ctx, leaf, v, !series)
					if err != nil {
						return nil, err
					}
					out = append(out, one)
				}
			}
		}
	}
	return out, nil
}

func (s *Server) describe(ctx context.Context, n *node, v version, beside bool) (Copy, error) {
	source, err := s.source(ctx, n, v, beside, "")
	if err != nil {
		return Copy{}, err
	}
	out := Copy{ID: v.ID, File: v.File, Season: n.Season, Episode: n.Number, Seconds: s.seconds(n, v.File)}
	for _, m := range source.MediaStreams {
		switch {
		case m.Type == "Audio":
			out.Audio = append(out.Audio, m.Language)
		case m.Type == "Subtitle" && m.IsExternal:
			out.Beside = append(out.Beside, m.Language)
		case m.Type == "Subtitle":
			out.Inside = append(out.Inside, m.Language)
		}
	}
	return out, nil
}

// CopyFile returns the file of one copy. The id of a film or an episode names no copy.
func (s *Server) CopyFile(ctx context.Context, id string) (media.File, error) {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return media.File{}, err
	}
	if n := snap.byID[id]; n != nil {
		for _, v := range n.Files {
			if v.ID == id {
				return v.File, nil
			}
		}
	}
	return media.File{}, ErrNoCopy
}

// Forget drops the last reading of the catalog, so that a file that was just removed is not listed.
func (s *Server) Forget() {
	s.lib.mu.Lock()
	defer s.lib.mu.Unlock()
	s.lib.snap = nil
}
