// Package tmdb reads film and series details from TMDB. It stands in for the lookups an external
// Jellyfin would do.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/naming"
)

const (
	defaultAPI     = "https://api.themoviedb.org/3"
	requestTimeout = 20 * time.Second
)

// defaultAPIKey is the built-in TMDB v3 API key, used automatically when no TMDB_API_KEY is
// configured (matching Jellyfin out-of-the-box behavior).
var defaultAPIKey = "f2e94b12b8858d7c4b1f936e1da911df"

// ErrNotFound means TMDB has no such entry.
var ErrNotFound = errors.New("not on TMDB")

// Client calls the TMDB API.
type Client struct {
	// Key is a v3 API key or a v4 read token.
	Key string
	// Base is the API root. Empty uses the public one.
	Base string
	HTTP *http.Client
}

// New returns a TMDB client using apiKey when set, or the built-in default key.
func New(apiKey string) *Client {
	return &Client{Key: EffectiveKey(apiKey)}
}

// EffectiveKey returns apiKey when non-empty, falling back to the built-in default key.
func EffectiveKey(apiKey string) string {
	if k := strings.TrimSpace(apiKey); k != "" {
		return k
	}
	return strings.TrimSpace(defaultAPIKey)
}

// Title is one film or series.
type Title struct {
	ID       int      `json:"id"`
	IMDb     string   `json:"imdb,omitempty"`
	Name     string   `json:"name"`
	Original string   `json:"original,omitempty"`
	Overview string   `json:"overview,omitempty"`
	Tagline  string   `json:"tagline,omitempty"`
	Date     string   `json:"date,omitempty"` // YYYY-MM-DD
	Rating   float64  `json:"rating,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	Minutes  int      `json:"minutes,omitempty"`
	Status   string   `json:"status,omitempty"`
	Poster   string   `json:"poster,omitempty"` // image path, such as /abc.jpg
	Backdrop string   `json:"backdrop,omitempty"`
	// Seasons says how long each season of a series is.
	Seasons []SeasonSize `json:"seasons,omitempty"`
	// People are the leading actors, the directors and the writers.
	People []Credit `json:"people,omitempty"`
	// Studios are the companies that made a film, or the networks of a series.
	Studios []string `json:"studios,omitempty"`
	// Collection is nil for a series, and for a film that is not part of one.
	Collection *Collection `json:"collection,omitempty"`
}

// SeasonSize is how many episodes a season has.
type SeasonSize struct {
	Number   int `json:"number"`
	Episodes int `json:"episodes"`
}

// Season is one season with its episodes.
type Season struct {
	Number   int       `json:"number"`
	Name     string    `json:"name"`
	Overview string    `json:"overview,omitempty"`
	Date     string    `json:"date,omitempty"`
	Poster   string    `json:"poster,omitempty"`
	Episodes []Episode `json:"episodes,omitempty"`
}

// Episode is one episode of a season.
type Episode struct {
	Number   int     `json:"number"`
	Name     string  `json:"name"`
	Overview string  `json:"overview,omitempty"`
	Date     string  `json:"date,omitempty"`
	Minutes  int     `json:"minutes,omitempty"`
	Rating   float64 `json:"rating,omitempty"`
	Still    string  `json:"still,omitempty"`
}

// Year is the year of a YYYY-MM-DD date, or zero.
func Year(date string) int {
	if len(date) < 4 {
		return 0
	}
	n, _ := strconv.Atoi(date[:4])
	return n
}

func kind(series bool) string {
	if series {
		return "tv"
	}
	return "movie"
}

type hit struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	OriginalTitle string `json:"original_title"`
	OriginalName  string `json:"original_name"`
	ReleaseDate   string `json:"release_date"`
	FirstAirDate  string `json:"first_air_date"`
}

func (h hit) named(want string) bool {
	for _, name := range []string{h.Title, h.Name, h.OriginalTitle, h.OriginalName} {
		if name != "" && naming.Fold(name) == want {
			return true
		}
	}
	return false
}

func (h hit) year() int { return max(Year(h.ReleaseDate), Year(h.FirstAirDate)) }

// Find returns the id of the one entry a title names. With a year, an entry one year off still
// counts, because release dates differ between countries. Two entries that fit equally well, such
// as a remake asked for without a year, are too ambiguous to pick between.
func (c *Client) Find(ctx context.Context, title string, year int, series bool) (int, bool, error) {
	want := naming.Fold(title)
	if want == "" {
		return 0, false, nil
	}
	var page struct {
		Results []hit `json:"results"`
	}
	if err := c.get(ctx, "/search/"+kind(series), url.Values{"query": {title}}, &page); err != nil {
		return 0, false, err
	}
	var exact, near []int
	for _, h := range page.Results {
		if !h.named(want) {
			continue
		}
		switch d := h.year() - year; {
		case year == 0 || d == 0:
			exact = append(exact, h.ID)
		case d == 1 || d == -1:
			near = append(near, h.ID)
		}
	}
	for _, ids := range [][]int{exact, near} {
		if len(ids) > 0 {
			return ids[0], len(ids) == 1, nil
		}
	}
	return 0, false, nil
}

// Movie returns the TMDB id of the one film with this title.
func (c *Client) Movie(ctx context.Context, title string) (int, bool, error) {
	return c.Find(ctx, title, 0, false)
}

// Meta returns the TMDB id and the IMDb id of the one entry with this title. year picks between
// films that share the title. It is not used for a series, whose file names carry a season's year.
func (c *Client) Meta(ctx context.Context, title string, year int, series bool) (id int, imdb string, ok bool, err error) {
	// The title alone comes first, so a wrong year in a name does not lose a unique title.
	id, ok, err = c.Find(ctx, title, 0, series)
	if err == nil && !ok && year != 0 && !series {
		id, ok, err = c.Find(ctx, title, year, series)
	}
	if err != nil || !ok {
		return 0, "", false, err
	}
	t, err := c.Title(ctx, id, series)
	if err != nil {
		return 0, "", false, err
	}
	return id, t.IMDb, true, nil
}

// ByTMDB returns the title behind an id. ok is false when no film, or no series, has it.
func (c *Client) ByTMDB(ctx context.Context, id int, series bool) (name string, year int, ok bool, err error) {
	t, err := c.Title(ctx, id, series)
	if errors.Is(err, ErrNotFound) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	return t.Name, Year(t.Date), t.Name != "", nil
}

// Title reads the details of a film or series.
func (c *Client) Title(ctx context.Context, id int, series bool) (Title, error) {
	var res struct {
		hit
		Overview string  `json:"overview"`
		Tagline  string  `json:"tagline"`
		Rating   float64 `json:"vote_average"`
		Runtime  int     `json:"runtime"`
		Status   string  `json:"status"`
		Poster   string  `json:"poster_path"`
		Backdrop string  `json:"backdrop_path"`
		Genres   []struct {
			Name string `json:"name"`
		} `json:"genres"`
		External struct {
			IMDb string `json:"imdb_id"`
		} `json:"external_ids"`
		Seasons []struct {
			Number   int `json:"season_number"`
			Episodes int `json:"episode_count"`
		} `json:"seasons"`
		Credits    Credits     `json:"credits"`
		Companies  []Named     `json:"production_companies"`
		Networks   []Named     `json:"networks"`
		Collection *Collection `json:"belongs_to_collection"`
	}
	q := url.Values{"append_to_response": {"external_ids,credits"}}
	if err := c.get(ctx, fmt.Sprintf("/%s/%d", kind(series), id), q, &res); err != nil {
		return Title{}, err
	}
	t := Title{
		ID: res.ID, IMDb: res.External.IMDb, Name: res.Title + res.Name, Original: res.OriginalTitle + res.OriginalName,
		Overview: res.Overview, Tagline: res.Tagline, Date: res.ReleaseDate + res.FirstAirDate, Rating: res.Rating,
		Minutes: res.Runtime, Status: res.Status, Poster: res.Poster, Backdrop: res.Backdrop,
		People: res.Credits.leading(), Collection: res.Collection,
	}
	studios := res.Companies
	if series {
		studios = res.Networks
	}
	for _, s := range studios {
		t.Studios = append(t.Studios, s.Name)
	}
	for _, g := range res.Genres {
		t.Genres = append(t.Genres, g.Name)
	}
	for _, s := range res.Seasons {
		t.Seasons = append(t.Seasons, SeasonSize{Number: s.Number, Episodes: s.Episodes})
	}
	return t, nil
}

// Season reads one season of a series.
func (c *Client) Season(ctx context.Context, series, number int) (Season, error) {
	var res struct {
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Date     string `json:"air_date"`
		Poster   string `json:"poster_path"`
		Episodes []struct {
			Number   int     `json:"episode_number"`
			Name     string  `json:"name"`
			Overview string  `json:"overview"`
			Date     string  `json:"air_date"`
			Runtime  int     `json:"runtime"`
			Rating   float64 `json:"vote_average"`
			Still    string  `json:"still_path"`
		} `json:"episodes"`
	}
	if err := c.get(ctx, fmt.Sprintf("/tv/%d/season/%d", series, number), nil, &res); err != nil {
		return Season{}, err
	}
	s := Season{Number: number, Name: res.Name, Overview: res.Overview, Date: res.Date, Poster: res.Poster}
	for _, e := range res.Episodes {
		s.Episodes = append(s.Episodes, Episode{
			Number: e.Number, Name: e.Name, Overview: e.Overview, Date: e.Date,
			Minutes: e.Runtime, Rating: e.Rating, Still: e.Still,
		})
	}
	return s, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, into any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	base := strings.TrimRight(c.Base, "/")
	if base == "" {
		base = defaultAPI
	}
	if q == nil {
		q = url.Values{}
	}
	key := EffectiveKey(c.Key)
	// A v4 token is a JWT, which has two dots. A v3 key has none.
	bearer := strings.Count(key, ".") == 2
	if !bearer {
		q.Set("api_key", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return errors.New("bad TMDB address")
	}
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		// The error text holds the URL with the key in it.
		return errors.New("TMDB could not be reached")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(res.Body).Decode(into)
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("TMDB answered %d", res.StatusCode)
	}
}
