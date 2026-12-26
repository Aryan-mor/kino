package jfapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	maxUserName = 64
	minPassword = 4
)

var errShortPassword = fmt.Errorf("the password needs at least %d characters", minPassword)

// Panel lets the desktop app manage the accounts and approve Quick Connect codes.
type Panel struct {
	Server *Server
	// Login is the first login, which the app shows.
	Login *FirstLogin
}

// Mount adds the routes under prefix, behind guard.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET "+prefix+"/users", guard(p.handleList))
	mux.HandleFunc("POST "+prefix+"/users", guard(p.handleCreate))
	mux.HandleFunc("POST "+prefix+"/users/{id}", guard(p.handleChange))
	mux.HandleFunc("DELETE "+prefix+"/users/{id}", guard(p.handleDelete))
	mux.HandleFunc("GET "+prefix+"/library", guard(p.handleLibrary))
	mux.HandleFunc("POST "+prefix+"/quick-connect/find", guard(p.handleFind))
	mux.HandleFunc("POST "+prefix+"/quick-connect/approve", guard(p.handleApprove))
}

type accountView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Admin     bool   `json:"admin"`
	Devices   int    `json:"devices"`
	LastSeen  string `json:"last_seen,omitempty"`
	CreatedAt string `json:"created_at"`
}

type deviceView struct {
	Name string `json:"name"`
	App  string `json:"app"`
}

func (p *Panel) handleList(w http.ResponseWriter, r *http.Request) {
	accounts, err := p.Server.store.Accounts(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	items := make([]accountView, 0, len(accounts))
	for _, a := range accounts {
		view := accountView{ID: a.ID, Name: a.Name, Admin: a.Admin, Devices: a.Devices, CreatedAt: a.Created.Format(time.RFC3339)}
		if !a.LastSeen.IsZero() {
			view.LastSeen = a.LastSeen.Format(time.RFC3339)
		}
		items = append(items, view)
	}
	writeJSON(w, map[string]any{"items": items})
}

type titleView struct {
	ID     string `json:"id"`
	Series bool   `json:"series"`
	Name   string `json:"name"`
	Year   int    `json:"year,omitempty"`
	TMDB   int    `json:"tmdbId,omitempty"`
	// Episodes is how many are in the library, in Seasons seasons.
	Seasons  int `json:"seasons,omitempty"`
	Episodes int `json:"episodes,omitempty"`
}

// handleLibrary lists the films and series, or those whose name holds the query.
func (p *Panel) handleLibrary(w http.ResponseWriter, r *http.Request) {
	titles, err := p.Server.Titles(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	term := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	items := []titleView{}
	for _, t := range titles {
		if !matchesSearch(term, t.Name) {
			continue
		}
		view := titleView{ID: t.ID, Series: t.Series, Name: t.Name, Year: t.Year, TMDB: t.TMDB}
		for _, s := range t.Seasons {
			if s.Have > 0 {
				view.Seasons++
				view.Episodes += s.Have
			}
		}
		items = append(items, view)
	}
	writeJSON(w, map[string]any{"items": items})
}

func (p *Panel) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Admin    bool   `json:"admin"`
	}
	if !readPanelBody(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > maxUserName {
		refusePanel(w, http.StatusBadRequest, "the name is too long")
		return
	}
	if !goodPassword(w, body.Password) {
		return
	}
	user, err := p.Server.store.CreateUser(r.Context(), name, body.Password, body.Admin)
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"id": user.ID})
}

// handleChange sets the password or the role. What is left out stays.
func (p *Panel) handleChange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password *string `json:"password"`
		Admin    *bool   `json:"admin"`
	}
	if !readPanelBody(w, r, &body) {
		return
	}
	if body.Password != nil && !goodPassword(w, *body.Password) {
		return
	}
	user, err := p.Server.store.User(r.Context(), r.PathValue("id"))
	if err != nil {
		p.fail(w, err)
		return
	}
	if body.Admin != nil {
		if err := p.Server.store.SetAdmin(r.Context(), user.ID, *body.Admin); err != nil {
			p.fail(w, err)
			return
		}
	}
	if body.Password != nil {
		if err := p.Server.store.SetPassword(r.Context(), user.ID, *body.Password); err != nil {
			p.fail(w, err)
			return
		}
		p.logFile(p.Login.replace(user.Name, *body.Password))
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) handleDelete(w http.ResponseWriter, r *http.Request) {
	user, err := p.Server.store.User(r.Context(), r.PathValue("id"))
	if err == nil {
		err = p.Server.store.DeleteUser(r.Context(), user.ID)
	}
	if err != nil {
		p.fail(w, err)
		return
	}
	p.logFile(p.Login.forget(user.Name))
	writeJSON(w, map[string]bool{"ok": true})
}

// logFile does not fail the request, because the account itself has changed already.
func (p *Panel) logFile(err error) {
	if err != nil {
		p.Server.log.Warn("cannot update the file with the first password", "err", err)
	}
}

func (p *Panel) handleFind(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if !readPanelBody(w, r, &body) {
		return
	}
	device, err := p.Server.WaitingDevice(body.Code)
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, deviceView{Name: device.Name, App: device.Client})
}

func (p *Panel) handleApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		UserID string `json:"user_id"`
	}
	if !readPanelBody(w, r, &body) {
		return
	}
	device, err := p.Server.ApproveCode(r.Context(), body.Code, body.UserID)
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, deviceView{Name: device.Name, App: device.Client})
}

func checkLength(password string) error {
	if len([]rune(password)) < minPassword {
		return errShortPassword
	}
	return nil
}

func goodPassword(w http.ResponseWriter, password string) bool {
	if err := checkLength(password); err != nil {
		refusePanel(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func readPanelBody(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into); err != nil {
		refusePanel(w, http.StatusBadRequest, "bad request")
		return false
	}
	return true
}

func (p *Panel) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoUser), errors.Is(err, ErrNoCode):
		refusePanel(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrUserExists), errors.Is(err, ErrLastAdmin):
		refusePanel(w, http.StatusConflict, err.Error())
	case errors.Is(err, errNoPassword):
		refusePanel(w, http.StatusBadRequest, err.Error())
	default:
		p.Server.log.Error("the accounts could not be changed", "err", err)
		refusePanel(w, http.StatusInternalServerError, "internal error")
	}
}

func refusePanel(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
