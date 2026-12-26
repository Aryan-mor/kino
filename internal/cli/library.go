package cli

import (
	"context"
	"net/url"
	"strings"
)

const libraryUsage = `Usage:
  kino library [TEXT]    List the films and series, or those with TEXT in the name
Add --json to print the answer as JSON.
`

type title struct {
	Series   bool   `json:"series"`
	Name     string `json:"name"`
	Year     int    `json:"year"`
	TMDB     int    `json:"tmdbId"`
	Seasons  int    `json:"seasons"`
	Episodes int    `json:"episodes"`
}

func runLibrary(ctx context.Context, a *app, words []string) error {
	query := url.Values{"query": {strings.Join(words, " ")}}
	return list(ctx, a, "/panel/library", query, "TYPE\tTITLE\tYEAR\tSEASONS\tEPISODES\tTMDB", func(t title) []any {
		return []any{kindOf(t.Series), t.Name, orBlank(t.Year), orBlank(t.Seasons), orBlank(t.Episodes), orBlank(t.TMDB)}
	})
}
