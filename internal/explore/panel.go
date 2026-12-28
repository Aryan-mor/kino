// Package explore lets the desktop app look at the files of a title, play one and delete one.
package explore

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"time"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

const maxBody = 1 << 10

// ErrStarting is returned by Delete while the service cannot reach the channel yet.
var ErrStarting = errors.New("the service is still starting")

// Library is what the panel needs of the media server. *jfapi.Server does.
type Library interface {
	Copies(ctx context.Context, series bool, tmdb int) ([]jfapi.Copy, error)
	CopyFile(ctx context.Context, id string) (media.File, error)
	Forget()
}

// Panel serves the files of the library to the desktop app.
type Panel struct {
	Library Library
	// ChannelID is the library channel. Only its files can be deleted: home videos and files of this
	// computer are numbered apart, so their message numbers mean other films there.
	ChannelID int64
	// Delete removes a post from the channel and from the library.
	Delete func(ctx context.Context, messageID int) error
	// Token opens the stream address of a file.
	Token string
	Log   *slog.Logger
}

// Mount adds the routes under prefix, behind guard.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	// A POST, because reading the subtitles beside a film can take longer than the app waits for a GET.
	mux.HandleFunc("POST "+prefix+"/explore/files", guard(p.handleFiles))
	mux.HandleFunc("GET "+prefix+"/explore/files/{id}/stream", guard(p.handleStream))
	mux.HandleFunc("DELETE "+prefix+"/explore/files/{id}", guard(p.handleDelete))
}

type fileView struct {
	ID      string `json:"id"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Name    string `json:"name"`
	Quality string `json:"quality"`
	Size    int64  `json:"size"`
	Seconds int    `json:"seconds"`
	AddedAt string `json:"added_at"`
	// Audio and Subtitles are inside the file, ExtraSubtitles are kept beside it.
	Audio          []string `json:"audio"`
	Subtitles      []string `json:"subtitles"`
	ExtraSubtitles []string `json:"extra_subtitles"`
	Deletable      bool     `json:"deletable"`
}

func (p *Panel) deletable(f media.File) bool {
	return f.Backend == "" && f.ChannelID == p.ChannelID
}

func (p *Panel) view(c jfapi.Copy) fileView {
	f := c.File
	name := f.FileName
	if name == "" {
		name = path.Base(f.RelPath)
	}
	return fileView{
		ID: c.ID, Season: c.Season, Episode: c.Episode, Name: name,
		Quality: subtitles.FileQuality(f.FileName, f.Caption), Size: f.Size, Seconds: c.Seconds,
		AddedAt: f.Date.UTC().Format(time.RFC3339),
		Audio:   c.Audio, Subtitles: c.Inside, ExtraSubtitles: c.Beside, Deletable: p.deletable(f),
	}
}

func (p *Panel) handleFiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type string `json:"type"`
		TMDB int    `json:"tmdb"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body)
	if err != nil || body.TMDB <= 0 || (body.Type != "movie" && body.Type != "tv") {
		refuse(w, http.StatusBadRequest, "bad request")
		return
	}
	copies, err := p.Library.Copies(r.Context(), body.Type == "tv", body.TMDB)
	if err != nil {
		p.fail(w, err)
		return
	}
	items := make([]fileView, 0, len(copies))
	for _, c := range copies {
		items = append(items, p.view(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleStream gives the path a player opens, on the address the app already uses.
func (p *Panel) handleStream(w http.ResponseWriter, r *http.Request) {
	f, err := p.Library.CopyFile(r.Context(), r.PathValue("id"))
	if err != nil {
		p.fail(w, err)
		return
	}
	address := library.New("", "", p.Token, f.ChannelID).StreamURL(f.MessageID)
	writeJSON(w, http.StatusOK, map[string]string{"path": address})
}

func (p *Panel) handleDelete(w http.ResponseWriter, r *http.Request) {
	// A delete that started must finish, also when the app stops waiting for the answer.
	ctx := context.WithoutCancel(r.Context())
	f, err := p.Library.CopyFile(ctx, r.PathValue("id"))
	if err != nil {
		p.fail(w, err)
		return
	}
	if !p.deletable(f) {
		refuse(w, http.StatusConflict, "this file is not in the channel, so it cannot be deleted here")
		return
	}
	err = p.Delete(ctx, f.MessageID)
	p.Library.Forget()
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, jfapi.ErrNoCopy):
		refuse(w, http.StatusNotFound, "this file is not in the library any more")
	case errors.Is(err, ErrStarting):
		refuse(w, http.StatusServiceUnavailable, err.Error())
	default:
		p.Log.Error("cannot work with a library file", "err", err)
		// The app takes 502 for a service that is away, and would hide the message.
		refuse(w, http.StatusInternalServerError, "that did not work, try again")
	}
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
