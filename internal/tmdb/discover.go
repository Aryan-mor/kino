package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// lastPage is the highest page number TMDB answers.
const lastPage = 500

// Kinds of entries a mixed list holds.
const (
	KindMovie = "movie"
	KindTV    = "tv"
)

// Entry is one film or series of a list.
type Entry struct {
	ID               int      `json:"id"`
	Kind             string   `json:"media_type"`
	Title            string   `json:"title"`
	Name             string   `json:"name"`
	OriginalTitle    string   `json:"original_title"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	OriginCountry    []string `json:"origin_country"`
	Overview         string   `json:"overview"`
	ReleaseDate      string   `json:"release_date"`
	FirstAirDate     string   `json:"first_air_date"`
	Poster           string   `json:"poster_path"`
	Backdrop         string   `json:"backdrop_path"`
	GenreIDs         []int    `json:"genre_ids"`
	Popularity       float64  `json:"popularity"`
	Rating           float64  `json:"vote_average"`
	Votes            int      `json:"vote_count"`
	Adult            bool     `json:"adult"`
	Video            bool     `json:"video"`
}

// Series reports that the entry is a series.
func (e Entry) Series() bool { return e.Kind == KindTV }

// Label is the name of the film or series.
func (e Entry) Label() string { return e.Title + e.Name }

// Year is the year the title came out, or zero.
func (e Entry) Year() int { return Year(e.ReleaseDate + e.FirstAirDate) }

// Page is one page of a list.
type Page struct {
	Page         int     `json:"page"`
	TotalPages   int     `json:"total_pages"`
	TotalResults int     `json:"total_results"`
	Results      []Entry `json:"results"`
}

// View picks a page of a list and the language of its texts. Zero fields take TMDB's defaults.
type View struct {
	Page     int
	Language string
}

func (v View) values() url.Values {
	q := url.Values{"page": {strconv.Itoa(min(max(v.Page, 1), lastPage))}}
	if v.Language != "" {
		q.Set("language", v.Language)
	}
	return q
}

// DiscoverMovies lists popular films.
func (c *Client) DiscoverMovies(ctx context.Context, v View) (Page, error) {
	return c.list(ctx, "/discover/movie", KindMovie, v.values())
}

// DiscoverTV lists popular series.
func (c *Client) DiscoverTV(ctx context.Context, v View) (Page, error) {
	return c.list(ctx, "/discover/tv", KindTV, v.values())
}

// Trending lists the films and series of the day.
func (c *Client) Trending(ctx context.Context, v View) (Page, error) {
	return c.list(ctx, "/trending/all/day", "", v.values())
}

// TrendingMovies lists the films of the day.
func (c *Client) TrendingMovies(ctx context.Context, v View) (Page, error) {
	return c.list(ctx, "/trending/movie/day", KindMovie, v.values())
}

// TrendingTV lists the series of the day.
func (c *Client) TrendingTV(ctx context.Context, v View) (Page, error) {
	return c.list(ctx, "/trending/tv/day", KindTV, v.values())
}

// Search looks for films and series by name.
func (c *Client) Search(ctx context.Context, text string, v View) (Page, error) {
	if text = strings.TrimSpace(text); text == "" {
		return Page{Page: 1, Results: []Entry{}}, nil
	}
	q := v.values()
	q.Set("query", text)
	return c.list(ctx, "/search/multi", "", q)
}

// list reads one page. Only a mixed list names the kind of each entry, so the others give it here.
// People and collections are left out.
func (c *Client) list(ctx context.Context, path, kind string, q url.Values) (Page, error) {
	q.Set("include_adult", "false")
	var res Page
	if err := c.get(ctx, path, q, &res); err != nil {
		return Page{}, err
	}
	res.TotalPages = min(res.TotalPages, lastPage)
	entries := make([]Entry, 0, len(res.Results))
	for _, e := range res.Results {
		if kind != "" {
			e.Kind = kind
		}
		if e.Kind == KindMovie || e.Kind == KindTV {
			entries = append(entries, e)
		}
	}
	res.Results = entries
	return res, nil
}

// Named is a genre, a company, a network or a keyword.
type Named struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Logo    string `json:"logo_path"`
	Country string `json:"origin_country"`
}

// Person is one member of the cast or the crew.
type Person struct {
	ID         int    `json:"id"`
	CreditID   string `json:"credit_id"`
	Name       string `json:"name"`
	Character  string `json:"character"`
	Job        string `json:"job"`
	Department string `json:"department"`
	Order      int    `json:"order"`
	Gender     int    `json:"gender"`
	Profile    string `json:"profile_path"`
}

// Video is a trailer or a clip.
type Video struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Site string `json:"site"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

// SeasonInfo is a season without its episodes.
type SeasonInfo struct {
	ID       int    `json:"id"`
	Number   int    `json:"season_number"`
	Episodes int    `json:"episode_count"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
	Date     string `json:"air_date"`
	Poster   string `json:"poster_path"`
}

// Details is the full page of a film or series.
type Details struct {
	Entry
	Tagline      string       `json:"tagline"`
	Status       string       `json:"status"`
	Homepage     string       `json:"homepage"`
	Runtime      int          `json:"runtime"`
	Runtimes     []int        `json:"episode_run_time"`
	Budget       int64        `json:"budget"`
	Revenue      int64        `json:"revenue"`
	LastAirDate  string       `json:"last_air_date"`
	InProduction bool         `json:"in_production"`
	SeasonCount  int          `json:"number_of_seasons"`
	EpisodeCount int          `json:"number_of_episodes"`
	Genres       []Named      `json:"genres"`
	Companies    []Named      `json:"production_companies"`
	Networks     []Named      `json:"networks"`
	Seasons      []SeasonInfo `json:"seasons"`
	Credits      Credits      `json:"credits"`
	External     struct {
		IMDb string `json:"imdb_id"`
		TVDB int    `json:"tvdb_id"`
	} `json:"external_ids"`
	Videos struct {
		Results []Video `json:"results"`
	} `json:"videos"`
}

// Details reads the full page of a film or series.
func (c *Client) Details(ctx context.Context, id int, series bool, language string) (Details, error) {
	q := url.Values{"append_to_response": {"credits,external_ids,videos"}}
	if language != "" {
		q.Set("language", language)
	}
	var d Details
	if err := c.get(ctx, fmt.Sprintf("/%s/%d", kind(series), id), q, &d); err != nil {
		return Details{}, err
	}
	d.Kind = kind(series)
	return d, nil
}
