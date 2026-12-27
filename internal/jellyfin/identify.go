package jellyfin

import (
	"context"
	"slices"
	"strconv"

	"github.com/Aryan-mor/kino/internal/naming"
)

// Identifier finds the TMDB id of a movie from its title alone, so a file posted without a year
// still gets its online metadata.
type Identifier struct{ Client *Client }

// Movie returns the TMDB id when exactly one TMDB entry carries the title. Two entries with the
// same title, such as a remake, are too ambiguous to pick between.
func (i Identifier) Movie(ctx context.Context, title string) (int, bool, error) {
	results, err := i.Client.SearchMovie(ctx, title)
	if err != nil {
		return 0, false, err
	}
	id, _, ok, err := pickMeta(title, results)
	return id, ok, err
}

// MovieMeta returns the TMDB id and the IMDb id of that same result.
// year, when not zero, picks between films that share the title.
func (i Identifier) MovieMeta(ctx context.Context, title string, year int) (tmdb int, imdb string, ok bool, err error) {
	results, err := i.Client.SearchMovie(ctx, title)
	if err != nil {
		return 0, "", false, err
	}
	tmdb, imdb, ok, err = pickMeta(title, results)
	if err != nil || ok || year == 0 {
		return tmdb, imdb, ok, err
	}
	return pickMeta(title, slices.DeleteFunc(results, func(r SearchResult) bool { return r.Year != year }))
}

// Series returns the TMDB id when exactly one series carries the title.
func (i Identifier) Series(ctx context.Context, title string) (int, bool, error) {
	id, _, ok, err := i.SeriesMeta(ctx, title)
	return id, ok, err
}

// SeriesMeta returns the TMDB id and the IMDb id of that same series.
func (i Identifier) SeriesMeta(ctx context.Context, title string) (tmdb int, imdb string, ok bool, err error) {
	results, err := i.Client.SearchSeries(ctx, title)
	if err != nil {
		return 0, "", false, err
	}
	return pickMeta(title, results)
}

// ByTMDB returns the title behind a TMDB id. ok is false when no film, or no series, has that id.
func (i Identifier) ByTMDB(ctx context.Context, tmdb int, series bool) (name string, year int, ok bool, err error) {
	kind := "Movie"
	if series {
		kind = "Series"
	}
	id := strconv.Itoa(tmdb)
	results, err := i.Client.remoteSearch(ctx, kind, map[string]any{"ProviderIds": map[string]string{"Tmdb": id}})
	if err != nil {
		return "", 0, false, err
	}
	for _, r := range results {
		// Other providers are asked too, and may answer with something else.
		if r.ProviderIDs["Tmdb"] == id && r.Name != "" {
			return r.Name, r.Year, true, nil
		}
	}
	return "", 0, false, nil
}

func pickTMDB(title string, results []SearchResult) (int, bool, error) {
	id, _, ok, err := pickMeta(title, results)
	return id, ok, err
}

// pickMeta chooses the one TMDB entry that the title names.
//
// Jellyfin asks several providers, and they do not agree on a name: the TMDB entry may carry the
// title in the server's metadata language while another provider has the original title and only
// an IMDb id. Both are the same show when they come from the same year, so an entry counts when it
// has the title itself, or when it has the same year as an entry that does.
func pickMeta(title string, results []SearchResult) (int, string, bool, error) {
	want := naming.Fold(title)
	years := map[int]bool{}
	for _, r := range results {
		if naming.Fold(r.Name) == want {
			years[r.Year] = true
		}
	}
	if len(years) == 0 {
		return 0, "", false, nil
	}
	found := map[string]bool{}
	imdb := ""
	for _, r := range results {
		sameShow := naming.Fold(r.Name) == want || (r.Year != 0 && years[r.Year])
		if !sameShow {
			continue
		}
		if id := r.ProviderIDs["Tmdb"]; id != "" {
			found[id] = true
		}
		if imdb == "" {
			imdb = r.ProviderIDs["Imdb"]
		}
	}
	if len(found) != 1 {
		return 0, "", false, nil
	}
	for id := range found {
		n, err := strconv.Atoi(id)
		if err != nil || n <= 0 {
			return 0, "", false, nil
		}
		return n, imdb, true, nil
	}
	return 0, "", false, nil
}
