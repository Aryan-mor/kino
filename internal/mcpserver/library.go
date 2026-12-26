package mcpserver

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Aryan-mor/kino/internal/kinoapi"
)

const (
	defaultLimit = 20
	maxLimit     = 100
	ticksPerMin  = 60 * 10_000_000
)

type searchIn struct {
	Query string `json:"query,omitempty" jsonschema:"part of the name; leave it out to list everything"`
	Type  string `json:"type,omitempty" jsonschema:"movie or series; leave it out for both"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many to list, 20 unless given, 100 at most"`
}

type libraryItem struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Title  string `json:"title"`
	Year   int    `json:"year,omitempty"`
	TMDB   string `json:"tmdb_id,omitempty"`
	Played bool   `json:"watched"`
}

type searchOut struct {
	Total int           `json:"total"`
	Items []libraryItem `json:"items"`
}

type showIn struct {
	ID string `json:"id" jsonschema:"the id search_library returned"`
}

type showOut struct {
	libraryItem
	Overview string   `json:"overview,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Minutes  int64    `json:"minutes,omitempty"`
	Files    []file   `json:"files,omitempty"`
	Seasons  []season `json:"seasons,omitempty"`
}

type file struct {
	Name      string   `json:"name"`
	Bytes     int64    `json:"bytes"`
	Height    int      `json:"height,omitempty"`
	Audio     []string `json:"audio,omitempty"`
	Subtitles []string `json:"subtitles,omitempty"`
}

type season struct {
	Number int `json:"number"`
	// Episodes are those in the library.
	Episodes []int `json:"episodes"`
}

// item is the part of Jellyfin's item that is used here.
type item struct {
	ID, Name, Type, Overview       string
	ProductionYear                 int
	IndexNumber, ParentIndexNumber *int
	CommunityRating                float64
	RunTimeTicks                   int64
	Genres                         []string
	ProviderIDs                    map[string]string `json:"ProviderIds"`
	UserData                       struct{ Played bool }
	MediaSources                   []struct {
		Name         string
		Size         int64
		MediaStreams []struct {
			Type, Language string
			Height         int
		}
	}
}

type page struct {
	Items            []item
	TotalRecordCount int
}

func (i item) short() libraryItem {
	kind := map[string]string{"Movie": "movie", "Series": "series", "Episode": "episode", "Season": "season"}[i.Type]
	return libraryItem{
		ID: i.ID, Type: cmp.Or(kind, i.Type), Title: i.Name, Year: i.ProductionYear, TMDB: i.ProviderIDs["Tmdb"], Played: i.UserData.Played,
	}
}

func (i item) files() []file {
	var out []file
	for _, source := range i.MediaSources {
		f := file{Name: source.Name, Bytes: source.Size}
		for _, track := range source.MediaStreams {
			switch language := cmp.Or(track.Language, "unknown"); track.Type {
			case "Video":
				f.Height = max(f.Height, track.Height)
			case "Audio":
				f.Audio = append(f.Audio, language)
			case "Subtitle":
				f.Subtitles = append(f.Subtitles, language)
			}
		}
		out = append(out, f)
	}
	return out
}

func (t tools) addLibrary() {
	add(t, &mcp.Tool{
		Name:        "search_library",
		Description: "Search the films and series that are in the library, by name.",
		Annotations: reads,
	}, searchLibrary)
	add(t, &mcp.Tool{
		Name: "show_title",
		Description: "Show one title of the library: description, files with their quality, audio and subtitle languages, and for a " +
			"series the episodes that are there.",
		Annotations: reads,
	}, showTitle)
}

func searchLibrary(ctx context.Context, api *kinoapi.Client, in searchIn) (searchOut, error) {
	kinds, err := itemTypes(in.Type)
	if err != nil {
		return searchOut{}, err
	}
	var found page
	err = api.Get(ctx, "/items", url.Values{
		"searchTerm": {in.Query}, "includeItemTypes": {kinds}, "recursive": {"true"}, "sortBy": {"SortName"},
		"limit": {strconv.Itoa(limitOf(in.Limit))},
	}, &found)
	out := searchOut{Total: found.TotalRecordCount, Items: []libraryItem{}}
	for _, i := range found.Items {
		out.Items = append(out.Items, i.short())
	}
	return out, err
}

func showTitle(ctx context.Context, api *kinoapi.Client, in showIn) (showOut, error) {
	path := "/items/" + url.PathEscape(in.ID)
	var i item
	if err := api.Get(ctx, path, nil, &i); err != nil {
		return showOut{}, err
	}
	out := showOut{
		libraryItem: i.short(), Overview: i.Overview, Genres: i.Genres, Rating: i.CommunityRating, Minutes: i.RunTimeTicks / ticksPerMin,
		Files: i.files(),
	}
	if i.Type != "Series" {
		return out, nil
	}
	var episodes page
	if err := api.Get(ctx, "/shows/"+url.PathEscape(in.ID)+"/episodes", nil, &episodes); err != nil {
		return showOut{}, err
	}
	out.Seasons = seasonsOf(episodes.Items)
	return out, nil
}

func seasonsOf(episodes []item) []season {
	var out []season
	for _, e := range episodes {
		if e.ParentIndexNumber == nil || e.IndexNumber == nil {
			continue
		}
		at := slices.IndexFunc(out, func(s season) bool { return s.Number == *e.ParentIndexNumber })
		if at < 0 {
			at, out = len(out), append(out, season{Number: *e.ParentIndexNumber})
		}
		out[at].Episodes = append(out[at].Episodes, *e.IndexNumber)
	}
	return out
}

func itemTypes(kind string) (string, error) {
	switch kind {
	case "":
		return "Movie,Series", nil
	case "movie":
		return "Movie", nil
	default:
		return "Series", oneOf("type", kind, "movie", "series")
	}
}

func limitOf(asked int) int { return min(max(cmp.Or(asked, defaultLimit), 1), maxLimit) }
