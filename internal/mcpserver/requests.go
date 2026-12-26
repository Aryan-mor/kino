package mcpserver

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Aryan-mor/kino/internal/kinoapi"
)

const (
	requestPath = "/api/v1/request"
	// allSeasons is the word of Seerr's API for every season.
	allSeasons = "all"
)

type listIn struct {
	State string `json:"state,omitempty" jsonschema:"pending, approved, available, failed or declined; leave it out for all"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many to list, 20 unless given, 100 at most"`
}

type request struct {
	ID      int64  `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title,omitempty"`
	Year    int    `json:"year,omitempty"`
	TMDB    int    `json:"tmdb_id,omitempty"`
	State   string `json:"state"`
	Seasons []int  `json:"seasons,omitempty"`
	By      string `json:"requested_by,omitempty"`
}

type listOut struct {
	Total int       `json:"total"`
	Items []request `json:"items"`
}

type findIn struct {
	Query string `json:"query" jsonschema:"the name of a film or series"`
}

type foundTitle struct {
	Type     string `json:"type"`
	TMDB     int    `json:"tmdb_id"`
	Title    string `json:"title"`
	Date     string `json:"release_date,omitempty"`
	Overview string `json:"overview,omitempty"`
	// Standing tells what Kino has of it.
	Standing string `json:"standing"`
}

type findOut struct {
	Items []foundTitle `json:"items"`
}

type requestIn struct {
	Type    string `json:"type" jsonschema:"movie or series"`
	TMDB    int    `json:"tmdb_id" jsonschema:"the tmdb_id find_title returned"`
	Seasons []int  `json:"seasons,omitempty" jsonschema:"for a series, the numbers of the wanted seasons; leave it out for all of them"`
}

// seerrRequest and seerrTitle are the parts of Seerr's answers that are used here.
type seerrRequest struct {
	ID    int64
	Type  string
	Title string
	Year  int
	State string
	Media struct {
		TMDB int `json:"tmdbId"`
	}
	Seasons     []struct{ SeasonNumber int }
	RequestedBy struct{ DisplayName string }
}

type seerrTitle struct {
	ID                                                          int
	MediaType, Title, Name, ReleaseDate, FirstAirDate, Overview string
	MediaInfo                                                   struct{ Status int }
}

// standings are the words for Seerr's numbers. A title it says nothing about is not there.
var standings = map[int]string{2: "requested", 3: "requested", 4: "partly in the library", 5: "in the library"}

func (r seerrRequest) view() request {
	out := request{
		ID: r.ID, Type: kindOf(r.Type), Title: r.Title, Year: r.Year, TMDB: r.Media.TMDB, State: r.State, By: r.RequestedBy.DisplayName,
	}
	for _, s := range r.Seasons {
		out.Seasons = append(out.Seasons, s.SeasonNumber)
	}
	return out
}

func kindOf(mediaType string) string {
	if mediaType == "tv" {
		return "series"
	}
	return mediaType
}

func (t tools) addRequests() {
	add(t, &mcp.Tool{
		Name: "list_requests",
		Description: "List what people asked for, newest first. waiting means that an administrator has to approve it, pending that the " +
			"search has not started, searching that Kino looks for it, available that it is in the library.",
		Annotations: reads,
	}, listRequests)
	add(t, &mcp.Tool{
		Name:        "find_title",
		Description: "Find a film or series on TMDB, also one that is not in the library, and see whether Kino has it. Needed to request it.",
		Annotations: reads,
	}, findTitle)
	add(t, &mcp.Tool{
		Name: "request_title",
		Description: "Ask Kino to find a film or series that is not in the library. It may need the approval of an administrator. " +
			"Asking again for the same title adds the new seasons to the request.",
		Annotations: changes(false),
	}, requestTitle)
}

func listRequests(ctx context.Context, api *kinoapi.Client, in listIn) (listOut, error) {
	if in.State != "" {
		if err := oneOf("state", in.State, "pending", "approved", "available", "failed", "declined"); err != nil {
			return listOut{}, err
		}
	}
	var found struct {
		PageInfo struct{ Results int }
		Results  []seerrRequest
	}
	err := api.Get(ctx, requestPath, url.Values{"filter": {in.State}, "take": {strconv.Itoa(limitOf(in.Limit))}}, &found)
	out := listOut{Total: found.PageInfo.Results, Items: []request{}}
	for _, r := range found.Results {
		out.Items = append(out.Items, r.view())
	}
	return out, err
}

func findTitle(ctx context.Context, api *kinoapi.Client, in findIn) (findOut, error) {
	var found struct{ Results []seerrTitle }
	err := api.Get(ctx, "/api/v1/search", url.Values{"query": {in.Query}}, &found)
	out := findOut{Items: []foundTitle{}}
	for _, r := range found.Results {
		out.Items = append(out.Items, foundTitle{
			Type: kindOf(r.MediaType), TMDB: r.ID, Title: cmp.Or(r.Title, r.Name), Date: cmp.Or(r.ReleaseDate, r.FirstAirDate),
			Overview: r.Overview, Standing: cmp.Or(standings[r.MediaInfo.Status], "not in the library"),
		})
	}
	return out, err
}

func requestTitle(ctx context.Context, api *kinoapi.Client, in requestIn) (request, error) {
	if err := oneOf("type", in.Type, "movie", "series"); err != nil {
		return request{}, err
	}
	body := map[string]any{"mediaType": "movie", "mediaId": in.TMDB}
	if in.Type == "series" {
		body["mediaType"], body["seasons"] = "tv", allSeasons
		if len(in.Seasons) > 0 {
			body["seasons"] = in.Seasons
		}
	}
	var saved seerrRequest
	err := api.Send(ctx, http.MethodPost, requestPath, body, &saved)
	return saved.view(), err
}
