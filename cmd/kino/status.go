package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/version"
)

// statusPage tells an administrator how the service is. It never holds a token or a password.
type statusPage struct {
	totals func(context.Context) (seerrapi.LibrarySize, seerrapi.Counts, error)
	bots   func() []panel.LiveBot
	cache  func() (used, limit int64)
}

type statusView struct {
	Version  string               `json:"version"`
	Library  seerrapi.LibrarySize `json:"library"`
	Requests seerrapi.Counts      `json:"requests"`
	Cache    cacheStatus          `json:"cache"`
	Bots     []botStatus          `json:"bots"`
}

type cacheStatus struct {
	UsedBytes int64 `json:"usedBytes"`
	// LimitBytes is zero when the cache may grow without a limit.
	LimitBytes int64 `json:"limitBytes"`
}

type botStatus struct {
	Name string `json:"name"`
	// Ready is a connected bot that is an administrator of the channel.
	Ready bool   `json:"ready"`
	Error string `json:"error,omitempty"`
	// WaitsUntil is when Telegram lets the bot work again.
	WaitsUntil string `json:"waitsUntil,omitempty"`
	ReadBytes  int64  `json:"readBytes"`
	Failures   int64  `json:"failures"`
}

// Mount adds the route under prefix, behind guard.
func (s *statusPage) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET "+prefix+"/status", guard(s.handle))
}

func (s *statusPage) handle(w http.ResponseWriter, r *http.Request) {
	view := statusView{Version: version.Version, Bots: []botStatus{}}
	var err error
	if view.Library, view.Requests, err = s.totals(r.Context()); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	view.Cache.UsedBytes, view.Cache.LimitBytes = s.cache()
	for _, b := range s.bots() {
		view.Bots = append(view.Bots, botStatusOf(b, time.Now()))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(view)
}

func botStatusOf(b panel.LiveBot, now time.Time) botStatus {
	out := botStatus{Name: b.Name, Ready: b.OK, Error: b.Error}
	if b.Counters == nil {
		return out
	}
	out.ReadBytes, out.Failures = b.Counters.ReadBytes, b.Counters.Failures
	if until := time.Unix(b.Counters.WaitUntilUnix, 0); until.After(now) {
		out.WaitsUntil = until.UTC().Format(time.RFC3339)
	}
	return out
}
