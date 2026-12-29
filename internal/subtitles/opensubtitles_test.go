package subtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// openSite stands in for opensubtitles.com, the host of its download links and the gateway a video is read
// from.
type openSite struct {
	video     []byte
	hits      string // the data of a search answer
	text      string // the subtitle behind every download link
	quota     bool
	searched  []string   // the hash of each search
	query     url.Values // the parameters of the last search
	downloads []int      // the file of each download
	linkKey   string
}

func (s *openSite) client(t *testing.T) (*OpenSubtitles, Meta) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video":
			http.ServeContent(w, r, "v.mkv", time.Time{}, bytes.NewReader(s.video))
		case "/link":
			s.linkKey = r.Header.Get("Api-Key")
			_, _ = io.WriteString(w, s.text)
		case "/subtitles":
			s.query = r.URL.Query()
			s.searched = append(s.searched, s.query.Get("moviehash"))
			if r.Header.Get("Api-Key") != "secret" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[%s]}`, s.hits)
		case "/download":
			var body struct {
				File int `json:"file_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.downloads = append(s.downloads, body.File)
			if s.quota {
				w.WriteHeader(http.StatusNotAcceptable)
				_, _ = fmt.Fprintf(w, `{"remaining":-1,"reset_time_utc":%q}`, time.Now().Add(3*time.Hour).UTC().Format(time.RFC3339))
				return
			}
			_, _ = fmt.Fprintf(w, `{"link":%q,"remaining":4}`, srv.URL+"/link")
		default:
			t.Errorf("asked for %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewOpenSubtitles("secret")
	c.api = srv.URL
	return c, Meta{TMDB: 7, Title: "Film", Year: 2020, FileName: "Film.2020.1080p.BluRay.mkv", URL: srv.URL + "/video"}
}

func openItem(file int, release string, exact bool) string {
	return fmt.Sprintf(`{"attributes":{"language":"de","release":%q,"download_count":1,"moviehash_match":%t,"files":[{"file_id":%d}]}}`,
		release, exact, file)
}

const germanSRT = "1\n00:00:01,000 --> 00:00:02,000\nHallo\n"

func saved(context.Context, Meta) bool { return true }

func TestMovieHash(t *testing.T) {
	ones := make([]byte, 2*hashBlock)
	for i := range hashBlock {
		ones[i] = 0xFF // 8192 times the largest number wraps around to -8192
	}
	for name, c := range map[string]struct {
		video []byte
		want  string
	}{
		"zeros":     {make([]byte, 2*hashBlock), "0000000000020000"},
		"wraps":     {ones, "000000000001e000"},
		"too short": {make([]byte, 2*hashBlock-1), ""},
	} {
		site := &openSite{video: c.video}
		_, m := site.client(t)
		if got, err := movieHash(t.Context(), m.URL); err != nil || got != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestOpenSubtitlesTakesTheSubtitleOfExactlyThisFile(t *testing.T) {
	site := &openSite{
		video: make([]byte, 2*hashBlock),
		hits:  openItem(1, "Film.2020.1080p.BluRay", false) + "," + openItem(2, "Film.WEB", true),
		text:  germanSRT,
	}
	c, m := site.client(t)
	r := &Resolver{Language: "de", OpenSubtitles: c, Saved: saved}
	got, err := r.FindReplacement(t.Context(), m, 0)
	if err != nil || got == nil || !strings.Contains(got.Text, "Hallo") {
		t.Fatalf("got %+v, %v", got, err)
	}
	if fmt.Sprint(site.downloads) != "[2]" || fmt.Sprint(site.searched) != "[0000000000020000]" || site.linkKey != "" {
		t.Errorf("downloads %v, searches %v, key sent to the link %q", site.downloads, site.searched, site.linkKey)
	}
}

func TestOpenSubtitlesSpendsOneDownloadOnAFileThatDoesNotFit(t *testing.T) {
	site := &openSite{hits: openItem(1, "Film", false) + "," + openItem(2, "Film.2020.1080p.BluRay", false), text: germanSRT}
	c, m := site.client(t)
	r := &Resolver{Language: "de", OpenSubtitles: c, Saved: saved}
	// Two seconds of text cannot belong to a film of an hour. The next lookup tries the next one, and then
	// nothing is left to spend a download on.
	for _, want := range []string{"[2]", "[2 1]", "[2 1]"} {
		if got, err := r.FindReplacement(t.Context(), m, 3600); err != nil || got != nil || fmt.Sprint(site.downloads) != want {
			t.Fatalf("got %+v, %v with downloads %v, want %s", got, err, site.downloads, want)
		}
	}
}

func TestAUsedUpDownloadQuota(t *testing.T) {
	gemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"1. Hallo"}]}}]}`))
	}))
	defer gemini.Close()
	site := &openSite{hits: openItem(1, "Film", false), quota: true}
	c, m := site.client(t)
	r := &Resolver{
		Language: "de", OpenSubtitles: c, Saved: saved, Gemini: NewGemini("key"),
		English: onePack{"1\n00:00:01,000 --> 00:00:02,000\nHello\n"},
	}
	r.Gemini.Base = gemini.URL

	for range 2 {
		got, err := r.FindReplacement(t.Context(), m, 0)
		if until, ok := QuotaOnly(err); got != nil || !ok || time.Until(until) < 2*time.Hour {
			t.Fatalf("got %+v, %v", got, err)
		}
	}
	// The second lookup searched again and did not ask for a download the site refuses.
	if len(site.searched) != 2 || len(site.downloads) != 1 {
		t.Errorf("%d searches, %d downloads", len(site.searched), len(site.downloads))
	}
	// A title the site has nothing for does not wait for the quota.
	site.hits = ""
	if got, err := r.FindReplacement(t.Context(), m, 0); err != nil || got == nil {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestAQuotaIsNotASharedLimit(t *testing.T) {
	quota := &QuotaError{Provider: "opensubtitles", Until: time.Now()}
	if _, ok := QuotaOnly(errors.Join(errors.Join(quota))); !ok {
		t.Error("a joined quota is a quota")
	}
	for _, err := range []error{nil, ErrLimited, errors.Join(errSubdlLimited, quota)} {
		if _, ok := QuotaOnly(err); ok {
			t.Errorf("%v is more than a quota", err)
		}
	}
	if !errors.Is(quota, ErrLimited) {
		t.Error("a quota is a limit")
	}
	mixed := errors.Join(quota, errors.New("network"))
	if _, ok := QuotaOnly(mixed); ok || SharedLimit(mixed) || SharedLimit(quota) {
		t.Error("a quota beside another failure neither waits for the quota nor rests the others")
	}
	for _, err := range []error{errSubdlLimited, errors.Join(quota, errSubdlLimited), fmt.Errorf("x: %w: %w", ErrLimited, io.EOF)} {
		if !SharedLimit(err) {
			t.Errorf("%v is a shared limit", err)
		}
	}
}

func TestCheckOpenSubtitlesRejectsABadKeyWithoutEchoingIt(t *testing.T) {
	c, _ := (&openSite{}).client(t)
	if err := c.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.key = "not-the-key"
	err := c.check(t.Context())
	if err == nil || strings.Contains(err.Error(), c.key) || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("err = %v", err)
	}
}
