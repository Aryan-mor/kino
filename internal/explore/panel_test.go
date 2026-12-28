package explore

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/media"
)

const channel = 77

type fakeLibrary struct {
	files     map[string]media.File
	forgotten int
}

func (f *fakeLibrary) Copies(_ context.Context, series bool, tmdb int) ([]jfapi.Copy, error) {
	if series || tmdb != 603 {
		return nil, nil
	}
	return []jfapi.Copy{{ID: "a1", File: f.files["a1"], Seconds: 60, Audio: []string{"eng"}, Inside: []string{"fas"}}}, nil
}

func (f *fakeLibrary) CopyFile(_ context.Context, id string) (media.File, error) {
	file, ok := f.files[id]
	if !ok {
		return media.File{}, jfapi.ErrNoCopy
	}
	return file, nil
}

func (f *fakeLibrary) Forget() { f.forgotten++ }

type rig struct {
	*testing.T
	mux     *http.ServeMux
	library *fakeLibrary
	deleted []int
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t, mux: http.NewServeMux(), library: &fakeLibrary{files: map[string]media.File{
		"a1": {MessageID: 9, ChannelID: channel, FileName: "The.Matrix.1999.1080p.mkv", Size: 5},
		// The same message number in the home channel and among the files of this computer.
		"b2": {MessageID: 9, ChannelID: 88},
		"c3": {MessageID: 9, Backend: "local", Key: "film.mkv"},
	}}}
	panel := &Panel{
		Library: r.library, ChannelID: channel, Token: "secret", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Delete: func(_ context.Context, id int) error {
			r.deleted = append(r.deleted, id)
			return nil
		},
	}
	panel.Mount(r.mux, "/panel", func(h http.HandlerFunc) http.HandlerFunc { return h })
	return r
}

func (r *rig) ask(status int, method, path string, body ...string) string {
	r.Helper()
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(strings.Join(body, ""))))
	if w.Code != status {
		r.Fatalf("%s %s answered %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func TestFilesOfATitle(t *testing.T) {
	r := newRig(t)
	body := r.ask(http.StatusOK, http.MethodPost, "/panel/explore/files", `{"type":"movie","tmdb":603}`)
	for _, part := range []string{`"id":"a1"`, `"quality":"1080p"`, `"subtitles":["fas"]`, `"deletable":true`} {
		if !strings.Contains(body, part) {
			t.Errorf("no %s in %s", part, body)
		}
	}
	r.ask(http.StatusBadRequest, http.MethodPost, "/panel/explore/files", `{"type":"song","tmdb":603}`)
	r.ask(http.StatusBadRequest, http.MethodPost, "/panel/explore/files", `{"type":"movie"}`)
}

func TestStreamAddress(t *testing.T) {
	r := newRig(t)
	if body := r.ask(http.StatusOK, http.MethodGet, "/panel/explore/files/a1/stream"); !strings.Contains(body, `"/s/secret/77/9"`) {
		t.Errorf("body = %s", body)
	}
	r.ask(http.StatusNotFound, http.MethodGet, "/panel/explore/files/zz/stream")
}

func TestOnlyFilesOfTheChannelAreDeleted(t *testing.T) {
	r := newRig(t)
	r.ask(http.StatusConflict, http.MethodDelete, "/panel/explore/files/b2")
	r.ask(http.StatusConflict, http.MethodDelete, "/panel/explore/files/c3")
	r.ask(http.StatusNotFound, http.MethodDelete, "/panel/explore/files/zz")
	if len(r.deleted) != 0 {
		t.Fatalf("deleted = %v", r.deleted)
	}
	r.ask(http.StatusOK, http.MethodDelete, "/panel/explore/files/a1")
	if !slices.Equal(r.deleted, []int{9}) || r.library.forgotten != 1 {
		t.Errorf("deleted = %v, forgotten = %d", r.deleted, r.library.forgotten)
	}
}
