package main

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/blockstore"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/front"
	"github.com/Aryan-mor/kino/internal/gateway"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/localplay"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

// A fresh start with nothing but the Telegram settings has to be ready for an app: the login is
// made, the app can sign in with it, and the library is there.
func TestStandaloneServesTheLibraryWithoutJellyfin(t *testing.T) {
	t.Setenv("PATH", "") // no ffprobe
	ctx, dir := t.Context(), t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		APIID: 1, APIHash: "hash", ChannelID: 5, BotTokens: []string{"111:abc"}, BotConcurrency: 1,
		DataDir: dir, LibraryDir: filepath.Join(dir, "library"), AdminUser: "admin", SubtitleLanguage: "en", SubtitleLanguages: []string{"en", "fa"},
	}
	cat, err := catalog.Open(filepath.Join(dir, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	film := media.File{
		MessageID: 1, ChannelID: 5, DocID: 9, Size: 10, FileName: "Arrival.2016.mkv", Caption: "tmdb 329865", Date: time.Unix(1, 0),
		RelPath: "Movies/Arrival (2016)/Arrival (2016).strm",
	}
	if err := cat.Put(ctx, film); err != nil {
		t.Fatal(err)
	}
	pool, err := newPool(cfg, cfg.BotTokens, log)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := blockstore.Open(filepath.Join(dir, "cache"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	engine := gateway.NewEngine(blocks, pool, log)
	// One film more lies in a folder of this computer, and a video without a title.
	cfg.LibraryDirs = []string{filepath.Join(dir, "films")}
	const inside = "the bytes of the film"
	if err := errors.Join(os.Mkdir(cfg.LibraryDirs[0], 0o755), os.WriteFile(filepath.Join(cfg.LibraryDirs[0], "The Matrix (1999) 1080p.mkv"), []byte(inside), 0o600),
		os.WriteFile(filepath.Join(cfg.LibraryDirs[0], "The Matrix (1999) 1080p.fa.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nسلام\n"), 0o600),
		os.WriteFile(filepath.Join(cfg.LibraryDirs[0], "VID_20240102_030405.mp4"), []byte("holiday"), 0o600)); err != nil {
		t.Fatal(err)
	}
	played, err := openPlayed(ctx, cfg, "", log)
	if err != nil {
		t.Fatal(err)
	}
	defer played.Cat.Close()
	played.Exclude = nil // the test keeps everything in one folder
	if err := played.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	streaming := gateway.Options{Token: "t", ChannelID: 5, LocalFiles: played.Cat, Backends: map[string]storage.Backend{localplay.Name: played.Files}}
	own, err := openBuiltin(ctx, cfg, cat, nil, played, pool, gateway.NewFileServer(engine, streaming, log), log)
	if err != nil {
		t.Fatal(err)
	}
	defer own.store.Close()
	if _, err := own.preparer(ctx, cfg, "", cat, pool, nil, engine, library.New(cfg.LibraryDir, "http://x", "t", 5), log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(builtinCredentialsFile(cfg)); err != nil {
		t.Error("the first login was not written down")
	}

	srv := httptest.NewServer(front.Handler(front.Options{Gateway: gateway.Handler(engine, cat, streaming, log), API: own.api, Requests: own.queue.Handler()}))
	defer srv.Close()
	login, err := json.Marshal(map[string]string{"Username": own.credentials().User, "Pw": own.credentials().Password})
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(srv.URL+"//Users/AuthenticateByName", "application/json", strings.NewReader(string(login)))
	if err != nil {
		t.Fatal(err)
	}
	var session struct{ AccessToken string }
	readJSON(t, res, &session)
	res, err = http.Get(srv.URL + "/Items?Recursive=true&api_key=" + session.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct{ ID, Name string }
	}
	readJSON(t, res, &page)
	if len(page.Items) != 3 || page.Items[0].Name != "Arrival" || page.Items[1].Name != "The Matrix" {
		t.Fatalf("the library holds %+v", page.Items)
	}
	local, err := played.Cat.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	matrix := slices.IndexFunc(local, func(f media.File) bool { return f.Size == int64(len(inside)) })
	// An app plays it like any other film, and ffprobe reads it over the same address as a post.
	for _, address := range []string{
		"/Videos/" + page.Items[1].ID + "/stream.mkv?static=true",
		strings.TrimPrefix(library.New("", srv.URL, "t", 0).StreamURL(local[matrix].MessageID), srv.URL),
	} {
		ask, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+address, nil)
		if err != nil {
			t.Fatal(err)
		}
		ask.Header.Set("Range", "bytes=4-8")
		res, err := http.DefaultClient.Do(ask)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusPartialContent || string(got) != inside[4:9] {
			t.Errorf("%s: %d %q %v", address, res.StatusCode, got, err)
		}
	}

	found := map[string]string{}
	for _, item := range page.Items {
		found[item.Name] = item.ID
	}
	for name, want := range map[string]string{"The Matrix": inside, "VID_20240102_030405": "holiday"} {
		res, err := http.Get(srv.URL + "/Videos/" + found[name] + "/stream?static=true")
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || string(got) != want {
			t.Errorf("%s: %d %q, the library holds %v", name, res.StatusCode, got, found)
		}
	}

	// The subtitle beside a video on this computer is offered with it, and is on at first.
	var play struct {
		MediaSources []struct {
			DefaultSubtitleStreamIndex int
			MediaStreams               []struct {
				Index                 int
				Language, DeliveryURL string
			}
		}
	}
	res, err = http.Get(srv.URL + "/Items/" + found["The Matrix"] + "/PlaybackInfo?api_key=" + session.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	readJSON(t, res, &play)
	streams := play.MediaSources[0].MediaStreams
	beside := streams[len(streams)-1]
	if beside.Language != "fas" || play.MediaSources[0].DefaultSubtitleStreamIndex != beside.Index {
		t.Fatalf("the player is offered %+v", play)
	}
	res, err = http.Get(srv.URL + beside.DeliveryURL)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || !strings.Contains(string(text), "سلام") {
		t.Errorf("the subtitle is %d %q %v", res.StatusCode, text, err)
	}

	// A favorite is spared by the country rule, as a request is.
	if wanted, err := own.wants(ctx, 329865, false); err != nil || wanted {
		t.Errorf("wanted before it was a favorite: %v, %v", wanted, err)
	}
	res, err = http.Post(srv.URL+"/UserFavoriteItems/"+page.Items[0].ID+"?api_key="+session.AccessToken, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if wanted, err := own.wants(ctx, 329865, false); err != nil || !wanted {
		t.Errorf("a favorite is not wanted: %v, %v", wanted, err)
	}

	// The same address and account serve requests, also when an app leaves a slash at its end.
	login, err = json.Marshal(map[string]string{"username": own.credentials().User, "password": own.credentials().Password})
	if err != nil {
		t.Fatal(err)
	}
	res, err = http.Post(srv.URL+"//api/v1/auth/jellyfin", "application/json", strings.NewReader(string(login)))
	if err != nil {
		t.Fatal(err)
	}
	var me struct{ JellyfinUsername string }
	readJSON(t, res, &me)
	if me.JellyfinUsername != "admin" || len(res.Cookies()) != 1 {
		t.Errorf("signed in for requests as %+v with %d cookies", me, len(res.Cookies()))
	}
}

func readJSON(t *testing.T, res *http.Response, into any) {
	t.Helper()
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s answered %d", res.Request.URL.Path, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		t.Fatal(err)
	}
}

func TestTitleLookupUsesDefaultKeyAndNeedsNoJellyfin(t *testing.T) {
	for _, c := range []struct {
		cfg  config.Config
		want bool
	}{
		{config.Config{}, true},
		{config.Config{TMDBAPIKey: "k"}, true},
		{config.Config{JellyfinManaged: true}, false},
		{config.Config{TMDBAPIKey: "k", JellyfinManaged: true}, false},
		{config.Config{TMDBAPIKey: "k", JellyfinURL: "http://jf"}, false},
	} {
		got := titleLookup(c.cfg)
		if (got != nil) != c.want {
			t.Errorf("%+v: %v", c.cfg, got != nil)
		}
		if c.cfg.TMDBAPIKey != "" && got != nil && got.Key != c.cfg.TMDBAPIKey {
			t.Errorf("expected override key %q, got %q", c.cfg.TMDBAPIKey, got.Key)
		}
	}
}
