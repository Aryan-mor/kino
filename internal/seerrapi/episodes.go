package seerrapi

import (
	"errors"
	"net/http"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

type missingView struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	// Aired is false for an episode that did not come out yet.
	Aired bool `json:"aired"`
}

// handleEpisodes lists the episodes of a season that are not in the library.
func (p *Panel) handleEpisodes(w http.ResponseWriter, r *http.Request) {
	if p.Service.o.Titles == nil {
		p.fail(w, ErrNoTMDB)
		return
	}
	id, number := intOf(r.PathValue("tmdb"), 0), intOf(r.PathValue("number"), -1)
	if id <= 0 || number < 0 {
		p.fail(w, tmdb.ErrNotFound)
		return
	}
	season, err := p.Service.o.Titles.Season(r.Context(), id, number)
	// TMDB need not list specials at all, and then none of them is known to be missing.
	if number == 0 && errors.Is(err, tmdb.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"items": []missingView{}})
		return
	}
	if err != nil {
		p.fail(w, fromTMDB(err))
		return
	}
	have, err := p.Service.standing(r.Context(), mediaKey{TV, id})
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": absent(season, have.title, p.Service.today())})
}

// absent lists the episodes of a season the library lacks, the ones that did not air yet included.
func absent(season tmdb.Season, t *jfapi.Title, today string) []missingView {
	listed := listedSeason{Number: season.Number, Count: len(season.Episodes), Date: season.Date}
	for _, e := range season.Episodes {
		listed.Episodes = append(listed.Episodes, listedEpisode{Number: e.Number, Date: e.Date})
	}
	had := map[Episode]bool{}
	for _, e := range inLibrary(t, []Season{{Number: season.Number}}) {
		had[e] = true
	}
	missing, aired := map[int]bool{}, map[int]bool{}
	for _, e := range listed.missing(had, today) {
		missing[e.Number] = true
	}
	for _, e := range listed.aired(today) {
		aired[e.Number] = true
	}
	out := []missingView{}
	for _, e := range season.Episodes {
		// An aired episode that missing leaves out is here, perhaps under another number.
		if had[Episode{season.Number, e.Number}] || (aired[e.Number] && !missing[e.Number]) {
			continue
		}
		out = append(out, missingView{Number: e.Number, Name: e.Name, Aired: aired[e.Number]})
	}
	return out
}
