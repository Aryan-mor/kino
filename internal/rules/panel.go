package rules

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Aryan-mor/kino/internal/events"
)

// Panel serves the rules to the desktop app and to the command line.
type Panel struct {
	Book *Book
	// Ready says which actions this installation can carry out with its settings.
	Ready map[Action]bool
}

// Mount adds the routes under prefix, behind guard.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET "+prefix+"/rules", guard(p.handleGet))
	mux.HandleFunc("POST "+prefix+"/rules", guard(p.handleSave))
	mux.HandleFunc("DELETE "+prefix+"/rules", guard(p.handleReset))
}

type actionView struct {
	ID    Action      `json:"id"`
	Event events.Name `json:"event"`
	// Ready is false when a setting the action needs is missing, so its rules have no effect.
	Ready bool `json:"ready"`
}

type view struct {
	Rules []Rule `json:"rules"`
	// Own is false while the defaults apply.
	Own     bool         `json:"own"`
	Actions []actionView `json:"actions"`
}

func (p *Panel) handleGet(w http.ResponseWriter, _ *http.Request) {
	list, own := p.Book.List()
	out := view{Rules: list, Own: own}
	for _, a := range actions {
		out.Actions = append(out.Actions, actionView{ID: a.Action, Event: a.Event, Ready: p.Ready[a.Action]})
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Panel) handleSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Rules is a pointer, so a body without the list does not count as an empty one.
		Rules *[]Rule `json:"rules"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Rules == nil {
		refuse(w, http.StatusBadRequest, "send the whole list of rules")
		return
	}
	if err := p.Book.Save(r.Context(), *body.Rules); errors.Is(err, ErrRule) {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	} else if err != nil {
		refuse(w, http.StatusInternalServerError, "cannot save the rules")
		return
	}
	p.handleGet(w, r)
}

func (p *Panel) handleReset(w http.ResponseWriter, r *http.Request) {
	if err := p.Book.Reset(r.Context()); err != nil {
		refuse(w, http.StatusInternalServerError, "cannot reset the rules")
		return
	}
	p.handleGet(w, r)
}

func refuse(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
