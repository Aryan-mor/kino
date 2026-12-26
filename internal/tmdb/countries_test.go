package tmdb

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPlacesAskOnceAndReportFailures(t *testing.T) {
	calls, down := 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case down:
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/movie/8":
			if r.URL.Query().Get("append_to_response") != "release_dates" {
				t.Errorf("a film was read without its releases: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"origin_country":["IN"],"release_dates":{"results":[{"release_dates":[{"type":4,"note":"Netflix"}]}]}}`))
		case r.URL.Path == "/tv/7":
			_, _ = w.Write([]byte(`{"origin_country":["kr"],"production_countries":[{"iso_3166_1":"KR"},{"iso_3166_1":"US"}],"networks":[{"id":213}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := &Places{Client: &Client{Key: "k", Base: srv.URL}}
	if got, err := p.Origin(t.Context(), 7, true); err == nil {
		t.Fatalf("a failed lookup gave %v", got)
	}
	down = false
	for range 2 {
		got, err := p.Origin(t.Context(), 7, true)
		if err != nil || !slices.Equal(got.Countries, []string{"KR", "US"}) || !slices.Equal(got.MadeFor, []string{"netflix"}) {
			t.Errorf("series = %+v, %v", got, err)
		}
		got, err = p.Origin(t.Context(), 8, false)
		if err != nil || !slices.Equal(got.Countries, []string{"IN"}) || !slices.Equal(got.MadeFor, []string{"netflix"}) {
			t.Errorf("film = %+v, %v", got, err)
		}
		if got, err := p.Origin(t.Context(), 7, false); err != nil || got.Countries != nil {
			t.Errorf("unknown film = %+v, %v", got, err)
		}
	}
	if calls != 4 {
		t.Errorf("TMDB was asked %d times", calls)
	}
}
