package indexer

import (
	"encoding/json"
	"net/http"
)

// Panel lets the desktop app take titles from excluded countries out of the library.
type Panel struct {
	// Indexer is nil until the service has started.
	Indexer func() *Indexer
}

// Mount adds the routes under prefix, behind guard. Listing is a POST because the first check of a
// large library asks TMDB about every title, which takes longer than the app waits for a GET.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST "+prefix+"/auto-filter/excluded", guard(p.started(handleExcluded)))
	mux.HandleFunc("POST "+prefix+"/auto-filter/excluded/remove", guard(p.started(handleRemoveExcluded)))
}

func (p *Panel) started(next func(http.ResponseWriter, *http.Request, *Indexer)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idx := p.Indexer()
		if idx == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the service is still starting"})
			return
		}
		next(w, r, idx)
	}
}

type excludedView struct {
	TitleRef
	Name      string   `json:"name"`
	Year      int      `json:"year,omitempty"`
	Countries []string `json:"countries"`
	Partner   bool     `json:"partner"`
	Files     int      `json:"files"`
}

func handleExcluded(w http.ResponseWriter, r *http.Request, idx *Indexer) {
	titles, unchecked, err := idx.Excluded(r.Context())
	if err != nil {
		idx.fail(w, err)
		return
	}
	items := make([]excludedView, 0, len(titles))
	for _, t := range titles {
		items = append(items, excludedView{TitleRef: t.TitleRef, Name: t.Name, Year: t.Year, Countries: t.Countries, Partner: t.Partner, Files: len(t.Files)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unchecked": unchecked})
}

func handleRemoveExcluded(w http.ResponseWriter, r *http.Request, idx *Indexer) {
	var body struct {
		Titles []TitleRef `json:"titles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Titles) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no titles were picked"})
		return
	}
	removed, err := idx.RemoveExcluded(r.Context(), body.Titles)
	if err != nil {
		idx.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}

func (x *Indexer) fail(w http.ResponseWriter, err error) {
	x.log.Error("cannot clean the library", "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the library could not be checked, try again"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
