package tmdb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/Aryan-mor/kino/internal/autofilter"
)

// Origin is the part of TMDB's answer about a film or series that tells where it comes from.
type Origin struct {
	OriginCountry       []string `json:"origin_country"`
	ProductionCountries []struct {
		Code string `json:"iso_3166_1"`
	} `json:"production_countries"`
	// Networks are those of a series.
	Networks []struct {
		ID int `json:"id"`
	} `json:"networks"`
	// Releases are those of a film. TMDB sends them when release_dates is appended.
	Releases struct {
		Results []struct {
			Dates []autofilter.Release `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
}

// NetworkIDs returns the TMDB ids of a series' networks.
func (o Origin) NetworkIDs() []int {
	var out []int
	for _, n := range o.Networks {
		out = append(out, n.ID)
	}
	return out
}

// MadeFor returns the streaming brands a film or series was made for. It is never nil.
func (o Origin) MadeFor(series bool) []string {
	if series {
		return autofilter.NetworksOf(o.NetworkIDs(), true)
	}
	var releases []autofilter.Release
	for _, country := range o.Releases.Results {
		releases = append(releases, country.Dates...)
	}
	return autofilter.FilmMadeFor(releases)
}

// Codes returns the ISO 3166-1 codes of the origin countries, then of the production countries. It is
// nil when TMDB names none.
func (o Origin) Codes() []string {
	named := slices.Clone(o.OriginCountry)
	for _, c := range o.ProductionCountries {
		named = append(named, c.Code)
	}
	var out []string
	for _, code := range named {
		if code = strings.ToUpper(strings.TrimSpace(code)); code != "" && !slices.Contains(out, code) {
			out = append(out, code)
		}
	}
	return out
}

// Places tells where titles come from. It asks TMDB once for each title.
type Places struct {
	Client *Client

	mu    sync.Mutex
	known map[string]autofilter.Title
}

// Origin returns the countries of a film or series, and the brands it was made for. No countries
// means TMDB names none. A failed lookup is an error and is not remembered.
func (p *Places) Origin(ctx context.Context, id int, series bool) (autofilter.Title, error) {
	path := fmt.Sprintf("/%s/%d", kind(series), id)
	p.mu.Lock()
	title, ok := p.known[path]
	p.mu.Unlock()
	if ok {
		return title, nil
	}
	var q url.Values
	if !series {
		q = url.Values{"append_to_response": {"release_dates"}}
	}
	var origin Origin
	if err := p.Client.get(ctx, path, q, &origin); err != nil && !errors.Is(err, ErrNotFound) {
		return autofilter.Title{}, err
	}
	title = autofilter.Title{Countries: origin.Codes(), MadeFor: origin.MadeFor(series)}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.known == nil {
		p.known = map[string]autofilter.Title{}
	}
	p.known[path] = title
	return title, nil
}
