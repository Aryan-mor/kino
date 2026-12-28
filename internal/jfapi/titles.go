package jfapi

import (
	"context"
	"strings"
	"time"
)

// Title is one film or series of the library.
type Title struct {
	// ID is the item id the apps use.
	ID     string
	Series bool
	Name   string
	Year   int
	// TMDB is zero when nothing names the title.
	TMDB    int
	Added   time.Time
	Seasons []SeasonCount
	// Files are the files of a film.
	Files []TitleFile
}

// TitleFile names one file of a film, so that another one can be told from it.
type TitleFile struct {
	Doc  int64  `json:"doc"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// SeasonCount is how much of a season is in the library. Total is zero when TMDB was not asked.
type SeasonCount struct {
	Number, Have, Total int
	// Episodes are the numbers of the episodes that are there.
	Episodes []int
}

// Titles lists the films and series of the library. A series also lists the seasons it lacks, when
// TMDB named them.
func (s *Server) Titles(ctx context.Context) ([]Title, error) {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var out []Title
	for _, view := range snap.views {
		for _, n := range view.Children {
			if n.Kind != kindMovie && n.Kind != kindSeries {
				continue
			}
			t := Title{ID: n.ID, Series: n.Kind == kindSeries, Name: n.Name, Year: n.Year, TMDB: s.details.tmdbID(n), Added: n.Added}
			if t.Series {
				t.Seasons = s.seasonCounts(n)
			}
			for _, v := range n.Files {
				t.Files = append(t.Files, TitleFile{Doc: v.File.DocID, Name: v.File.FileName, Size: v.File.Size})
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// MovieFolder is the folder under Movies of the film with this TMDB id, or "" when the library
// lacks it.
func (s *Server) MovieFolder(ctx context.Context, tmdb int) (string, error) {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return "", err
	}
	for _, view := range snap.views {
		for _, n := range view.Children {
			if n.Kind != kindMovie || s.details.tmdbID(n) != tmdb {
				continue
			}
			for _, v := range n.Files {
				if parts := strings.Split(v.File.RelPath, "/"); len(parts) == 3 && parts[0] == "Movies" {
					return parts[1], nil
				}
			}
		}
	}
	return "", nil
}

func (s *Server) seasonCounts(series *node) []SeasonCount {
	var out []SeasonCount
	at := map[int]int{}
	for _, season := range series.Children {
		at[season.Season] = len(out)
		count := SeasonCount{Number: season.Season, Have: len(season.Children)}
		for _, episode := range season.Children {
			count.Episodes = append(count.Episodes, episode.Number)
		}
		out = append(out, count)
	}
	known := s.details.get(series).Title
	if known == nil {
		return out
	}
	for _, size := range known.Seasons {
		if i, ok := at[size.Number]; ok {
			out[i].Total = size.Episodes
			continue
		}
		out = append(out, SeasonCount{Number: size.Number, Total: size.Episodes})
	}
	return out
}
