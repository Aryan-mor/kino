package explore

import (
	"context"
	"errors"
	"fmt"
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
	favorites map[string]bool
}

func favoriteKey(userID string, series bool, tmdb int) string {
	return fmt.Sprint(userID, series, tmdb)
}

func (f *fakeLibrary) Favorite(_ context.Context, userID string, series bool, tmdb int) (bool, error) {
	return f.favorites[favoriteKey(userID, series, tmdb)], nil
}

func (f *fakeLibrary) SetFavorite(_ context.Context, userID string, series bool, tmdb int, favorite bool) error {
	f.favorites[favoriteKey(userID, series, tmdb)] = favorite
	return nil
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
	panel   *Panel
	deleted []int
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t, mux: http.NewServeMux(), library: &fakeLibrary{favorites: map[string]bool{}, files: map[string]media.File{
		"a1": {MessageID: 9, ChannelID: channel, FileName: "The.Matrix.1999.1080p.mkv", Size: 5},
		// The same message number in the home channel and among the files of this computer.
		"b2": {MessageID: 9, ChannelID: 88},
		"c3": {MessageID: 9, Backend: "local", Key: "film.mkv"},
	}}}
	panel := &Panel{
		Library: r.library, ChannelID: channel, Token: "secret",
		Owner: func(context.Context) (string, error) { return "owner", nil }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Delete: func(_ context.Context, id int) error {
			r.deleted = append(r.deleted, id)
			return nil
		},
	}
	r.panel = panel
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

func TestTheFavoriteOfTheOwner(t *testing.T) {
	r := newRig(t)
	const film = `{"type":"movie","tmdb":603}`
	for _, want := range []string{"true", "false"} {
		body := r.ask(http.StatusOK, http.MethodPost, "/panel/explore/favorite", `{"type":"movie","tmdb":603,"favorite":`+want+`}`)
		if !strings.Contains(body, `"favorite":`+want) {
			t.Errorf("body = %s", body)
		}
		if body = r.ask(http.StatusOK, http.MethodPost, "/panel/explore/files", film); !strings.Contains(body, `"favorite":`+want) {
			t.Errorf("body = %s", body)
		}
	}
	r.ask(http.StatusBadRequest, http.MethodPost, "/panel/explore/favorite", film)
	r.ask(http.StatusBadRequest, http.MethodPost, "/panel/explore/favorite", `{"type":"song","tmdb":603,"favorite":true}`)
}

func TestFilesAreListedWhenTheFavoriteCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.panel.Owner = func(context.Context) (string, error) { return "", errors.New("no account") }
	body := r.ask(http.StatusOK, http.MethodPost, "/panel/explore/files", `{"type":"movie","tmdb":603}`)
	if !strings.Contains(body, `"id":"a1"`) || strings.Contains(body, "favorite") {
		t.Errorf("body = %s", body)
	}
}
