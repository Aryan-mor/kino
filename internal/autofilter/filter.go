// Package autofilter decides which automatically added titles are kept. A person picks genres,
// origin countries, original languages and streaming networks to include or exclude. A title a
// person asked for in Seerr never passes through it.
package autofilter

import (
	"slices"
	"strings"
)

// DefaultGenres are the genres a title may have when no part of the filter is set.
var DefaultGenres = []string{
	"Action", "Adventure", "Animation", "Comedy", "Crime", "Documentary", "Drama", "Family", "Fantasy",
	"History", "Horror", "Music", "Mystery", "Romance", "Science Fiction", "Thriller", "War", "Western",
	"Action & Adventure", "Sci-Fi & Fantasy", "War & Politics", "Kids",
}

// Rule is one part of the filter. Values are compared without regard to case.
type Rule struct {
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

// Empty reports that the rule has no values.
func (r Rule) Empty() bool { return len(r.Include) == 0 && len(r.Exclude) == 0 }

type verdict int

const (
	neutral verdict = iota
	positive
	reject
)

// judge rates one part. A title with an excluded value is rejected. With an include list, a match
// is positive and no match is rejected. Otherwise the part has no say.
func (r Rule) judge(values []string) verdict {
	if r.Empty() {
		return neutral
	}
	if anyIn(r.Exclude, values) {
		return reject
	}
	if len(r.Include) == 0 {
		return neutral
	}
	if anyIn(r.Include, values) {
		return positive
	}
	return reject
}

func anyIn(list, values []string) bool {
	for _, v := range values {
		for _, x := range list {
			if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(v)) {
				return true
			}
		}
	}
	return false
}

// Filter is what auto-added content may be. The parts are joined with OR: a title positive in one
// part is kept even when another part rejects it. With no part positive, any rejection drops it.
type Filter struct {
	// AllowAdult lets titles flagged as adult, or with an erotic genre, through. It is checked
	// before the parts, so no include can override it.
	AllowAdult bool `json:"allow_adult"`
	// Genres are English TMDB genre names.
	Genres Rule `json:"genres"`
	// Countries are ISO 3166-1 alpha-2 codes of the origin country.
	Countries Rule `json:"countries"`
	// Languages are ISO 639-1 codes of the original language.
	Languages Rule `json:"languages"`
	// Networks are ids from Networks.
	Networks Rule `json:"networks"`
	// CountryExceptions are ids from Networks. The country rule never rejects what was made for them.
	CountryExceptions []string `json:"country_exceptions"`
}

// Configured reports that at least one part has values. An unconfigured filter keeps the old
// behaviour: only titles with one of DefaultGenres pass.
func (f Filter) Configured() bool {
	return !f.Genres.Empty() || !f.Countries.Empty() || !f.Languages.Empty() || !f.Networks.Empty()
}

// BlocksCountry reports that a title's countries fall outside the country rule. No countries means
// they are not known, which is not a block. Countries are judged on their own, so an include in
// another part cannot keep an excluded country in the library. Only CountryExceptions can.
func (f Filter) BlocksCountry(t Title) bool {
	return len(t.Countries) > 0 && f.Countries.judge(t.Countries) == reject && !f.excuses(t)
}

func (f Filter) excuses(t Title) bool { return anyIn(f.CountryExceptions, t.MadeFor) }

// Title is what is known about one title. A nil Countries, Networks or MadeFor means not known yet;
// Allows may then ask for more.
type Title struct {
	Adult     bool
	Genres    []string
	Countries []string
	Languages []string
	Networks  []string
	// MadeFor are the networks that had the title made or bought it instead of a cinema release.
	// Networks also names those that only show a film.
	MadeFor []string
}

// Allows reports whether an auto-added title is kept. more fetches the countries and networks
// that are not known yet. It is called at most once, and only when they can change the answer.
// Values still unknown after it count as none, so that part cannot be positive.
func (f Filter) Allows(t Title, more func() Title) bool {
	if !f.AllowAdult && (t.Adult || erotic(t.Genres)) {
		return false
	}
	f = f.effective()
	if more != nil && f.needsMore(t) {
		d := more()
		if t.Countries == nil {
			t.Countries = d.Countries
		}
		if t.Networks == nil {
			t.Networks = d.Networks
		}
		if t.MadeFor == nil {
			t.MadeFor = d.MadeFor
		}
	}
	if f.Countries.judge(t.Countries) == reject && f.excuses(t) {
		f.Countries = Rule{}
	}
	return combine(f.verdicts(t))
}

func erotic(genres []string) bool {
	for _, g := range genres {
		if strings.Contains(strings.ToLower(g), "erotic") {
			return true
		}
	}
	return false
}

// effective fills in DefaultGenres when nothing is set.
func (f Filter) effective() Filter {
	if !f.Configured() {
		f.Genres.Include = DefaultGenres
	}
	return f
}

type part struct {
	rule   Rule
	values []string
	known  bool
}

func (f Filter) parts(t Title) []part {
	return []part{
		{f.Genres, t.Genres, true},
		{f.Languages, t.Languages, true},
		{f.Countries, t.Countries, t.Countries != nil},
		{f.Networks, t.Networks, t.Networks != nil},
	}
}

func (f Filter) verdicts(t Title) []verdict {
	var out []verdict
	for _, p := range f.parts(t) {
		out = append(out, p.rule.judge(p.values))
	}
	return out
}

func combine(vs []verdict) bool {
	rejected := false
	for _, v := range vs {
		if v == positive {
			return true
		}
		if v == reject {
			rejected = true
		}
	}
	return !rejected
}

// needsMore reports whether the unknown parts can still change the answer.
func (f Filter) needsMore(t Title) bool {
	excusable := len(f.CountryExceptions) > 0 && t.MadeFor == nil && t.Countries != nil && f.Countries.judge(t.Countries) == reject
	if excusable {
		f.Countries = Rule{}
	}
	rejected, pending, mayPass := false, false, false
	for _, p := range f.parts(t) {
		if !p.known {
			if !p.rule.Empty() {
				pending = true
				mayPass = mayPass || len(p.rule.Include) > 0
			}
			continue
		}
		switch p.rule.judge(p.values) {
		case positive:
			return false
		case reject:
			rejected = true
		}
	}
	// An exclude-only part can only reject, which changes nothing once another part has.
	return pending && (mayPass || !rejected) || excusable && !rejected
}

// Network is a streaming brand. Series are matched by TMDB network id, films by TMDB watch
// provider id (flat-rate streaming in any region).
type Network struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TV        []int  `json:"-"`
	Providers []int  `json:"-"`
	// Note is how TMDB names the brand on a digital release, in lower case and without spaces.
	Note string `json:"-"`
}

// Networks are the brands a person can pick. The TMDB ids are assumed from TMDB's public data and
// may need updating when a brand changes.
var Networks = []Network{
	{ID: "netflix", Name: "Netflix", TV: []int{213}, Providers: []int{8}, Note: "netflix"},
	{ID: "prime_video", Name: "Prime Video", TV: []int{1024}, Providers: []int{9, 119}, Note: "prime"},
	{ID: "disney_plus", Name: "Disney+", TV: []int{2739}, Providers: []int{337}, Note: "disney+"},
	{ID: "apple_tv_plus", Name: "Apple TV+", TV: []int{2552}, Providers: []int{350}, Note: "appletv+"},
	{ID: "hbo_max", Name: "HBO / Max", TV: []int{49, 3186}, Providers: []int{1899, 384}, Note: "max"},
	{ID: "hulu", Name: "Hulu", TV: []int{453}, Providers: []int{15}, Note: "hulu"},
	{ID: "paramount_plus", Name: "Paramount+", TV: []int{4330}, Providers: []int{531}, Note: "paramount+"},
}

// NetworksOf maps TMDB ids to brand ids. tv picks network ids, otherwise watch provider ids. The
// result is never nil, so the networks count as known.
func NetworksOf(ids []int, tv bool) []string {
	out := []string{}
	for _, n := range Networks {
		list := n.Providers
		if tv {
			list = n.TV
		}
		if hasInt(list, ids) {
			out = append(out, n.ID)
		}
	}
	return out
}

// Release is one release of a film, as TMDB lists it.
type Release struct {
	Type int    `json:"type"`
	Note string `json:"note"`
}

// TMDB release types.
const (
	theatrical = 3
	digital    = 4
)

// FilmMadeFor returns the brand a film was released on instead of in cinemas. TMDB does not say who
// ordered a film, and streaming services also show thousands they only licensed. So a wide cinema
// release, or a digital release on another service, means none. The result is never nil.
func FilmMadeFor(releases []Release) []string {
	notes := []string{}
	for _, r := range releases {
		if r.Type == theatrical {
			return []string{}
		}
		note := strings.ToLower(strings.Join(strings.Fields(r.Note), ""))
		if r.Type == digital && note != "" {
			notes = append(notes, note)
		}
	}
	for _, n := range Networks {
		elsewhere := func(note string) bool { return !strings.Contains(note, n.Note) }
		if len(notes) > 0 && !slices.ContainsFunc(notes, elsewhere) {
			return []string{n.ID}
		}
	}
	return []string{}
}

func hasInt(list, ids []int) bool {
	for _, a := range list {
		for _, b := range ids {
			if a == b {
				return true
			}
		}
	}
	return false
}
