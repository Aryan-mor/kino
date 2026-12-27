package seerrapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPanelInfo(t *testing.T) {
	r := newRig(t, true)
	app := r.anonymous()
	app.do(http.StatusCreated, http.MethodPost, "/panel/requests", `{"mediaType":"movie","tmdbId":27205}`, nil)
	var info infoView
	app.get("/panel/kino-info", &info)
	if !info.Standalone || !info.TMDBConfigured || info.AdminUsername != adminName || info.AdminID == "" {
		t.Errorf("info = %+v", info)
	}
	if info.LocalURL != "http://localhost:8099" || !slices.Equal(info.LANURLs, []string{"http://192.168.1.4:8099"}) {
		t.Errorf("addresses = %q, %v", info.LocalURL, info.LANURLs)
	}
	if info.Library != (LibrarySize{Movies: 1, Shows: 1, Episodes: 3}) {
		t.Errorf("library = %+v", info.Library)
	}
	if info.Cache != (cacheView{UsedBytes: 300, LimitBytes: 1000}) {
		t.Errorf("cache = %+v", info.Cache)
	}
	if info.Requests.Total != 1 || info.Requests.Pending != 1 {
		t.Errorf("requests = %+v", info.Requests)
	}
	if info.AdminPassword != password {
		t.Error("the paired app did not get the admin password")
	}
}

func TestPanelRequests(t *testing.T) {
	r := newRig(t, false)
	app := r.anonymous()
	var made requestView
	app.do(http.StatusCreated, http.MethodPost, "/panel/requests",
		`{"mediaType":"tv","tmdbId":700,"title":"New Show","year":2024,"posterPath":"/p.jpg","seasons":[2,1,2]}`, &made)
	if made.Title != "New Show" || made.Year != 2024 || made.PosterPath != "/p.jpg" || made.Status != Pending || made.RequestedBy != adminName ||
		!slices.Equal(made.Seasons, []int{1, 2}) {
		t.Errorf("request = %+v", made)
	}
	var list struct {
		Items  []requestView
		Counts Counts
	}
	app.get("/panel/requests", &list)
	if len(list.Items) != 1 || list.Items[0].ID != made.ID || list.Counts.Total != 1 {
		t.Errorf("list = %+v", list)
	}
	app.do(http.StatusOK, http.MethodDelete, fmt.Sprintf("/panel/requests/%d", made.ID), "", nil)
	var failure map[string]string
	app.do(http.StatusNotFound, http.MethodDelete, fmt.Sprintf("/panel/requests/%d", made.ID), "", &failure)
	if failure["error"] == "" {
		t.Error("a failure has no text")
	}
	app.do(http.StatusBadRequest, http.MethodPost, "/panel/requests", `{"mediaType":"tv"}`, nil)
	app.do(http.StatusBadRequest, http.MethodPost, "/panel/requests", `nonsense`, nil)
}

func TestPanelDiscover(t *testing.T) {
	r := newRig(t, true)
	app := r.anonymous()
	app.do(http.StatusCreated, http.MethodPost, "/panel/requests", `{"mediaType":"movie","tmdbId":27205}`, nil)
	for query, want := range map[string]string{
		"":                          "The Matrix:true:false: Some Show:true:true:",
		"?type=movie":               "The Matrix:true:false: Inception:false:false:pending",
		"?type=tv":                  "Some Show:true:true: New Show:false:false:",
		"?query=new":                "Inception:false:false:pending New Show:false:false:",
		"?query=new&type=tv":        "New Show:false:false:",
		"?query=new&type=any":       "Inception:false:false:pending New Show:false:false:",
		"?type=movie&list=trending": "Inception:false:false:pending",
		"?type=tv&list=trending":    "New Show:false:false:",
	} {
		var page struct{ Items []discoverView }
		app.get("/panel/discover"+query, &page)
		var got []string
		for _, i := range page.Items {
			got = append(got, fmt.Sprintf("%s:%t:%t:%s", i.Title, i.InLibrary, i.Partial, i.RequestStatus))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q listed %q, want %q", query, strings.Join(got, " "), want)
		}
	}
}

func TestPanelDiscoverNeedsAKey(t *testing.T) {
	r := newRig(t, false)
	var body map[string]string
	r.anonymous().do(http.StatusServiceUnavailable, http.MethodGet, "/panel/discover", "", &body)
	if !strings.Contains(body["error"], "TMDB_API_KEY") {
		t.Errorf("error = %q", body["error"])
	}
}
