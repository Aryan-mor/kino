package cli

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const requestUsage = `Usage:
  kino request                                         List the requests
  kino request find TEXT                               Find the TMDB number of a title
  kino request add movie NUMBER                        Request a film by its TMDB number
  kino request add series NUMBER [--seasons 1,2]       Request a series, or some of its seasons
  kino request approve ID                              Approve a request that waits
  kino request decline ID                              Decline it
Add --json to print the answer as JSON.
`

const (
	requestsPath = "/panel/requests"
	// The API calls a series tv, as TMDB does.
	tv = "tv"
)

type request struct {
	ID          int64  `json:"id"`
	MediaType   string `json:"mediaType"`
	Title       string `json:"title"`
	Year        int    `json:"year"`
	Status      string `json:"status"`
	RequestedBy string `json:"requestedBy"`
	Seasons     []int  `json:"seasons"`
}

type found struct {
	MediaType string `json:"mediaType"`
	TMDB      int    `json:"tmdbId"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	InLibrary bool   `json:"inLibrary"`
	Status    string `json:"requestStatus"`
}

func runRequest(ctx context.Context, a *app, words []string) error {
	if len(words) == 0 {
		words = []string{"list"}
	}
	switch command, rest := words[0], words[1:]; {
	case command == "list" && len(rest) == 0:
		return list(ctx, a, requestsPath, nil, "ID\tTYPE\tTITLE\tYEAR\tSEASONS\tSTATUS\tREQUESTED BY", func(r request) []any {
			return []any{r.ID, kindOf(r.MediaType == tv), r.Title, orBlank(r.Year), numbers(r.Seasons), r.Status, r.RequestedBy}
		})
	case command == "find" && len(rest) > 0:
		return a.find(ctx, strings.Join(rest, " "))
	case command == "add" && len(rest) == 2:
		return a.request(ctx, rest[0], rest[1])
	case (command == "approve" || command == "decline") && len(rest) == 1:
		id, err := number(rest[0])
		if err != nil {
			return err
		}
		return a.decide(ctx, id, command)
	default:
		return errUsage
	}
}

// decide checks the request first, because the service answers the same when there is nothing to decide.
func (a *app) decide(ctx context.Context, id int, command string) error {
	requests, _, err := items[request](ctx, a, requestsPath, nil)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(requests, func(r request) bool { return r.ID == int64(id) })
	if at < 0 {
		return fmt.Errorf("there is no request %d", id)
	}
	done := "Declined."
	if command == "approve" {
		done = "Approved."
	}
	if status := requests[at].Status; status != "waiting" && (command != "approve" || status != "declined") {
		return fmt.Errorf("request %d does not wait for an answer, it is %s", id, status)
	}
	return a.post(ctx, fmt.Sprintf("%s/%d/%s", requestsPath, id, command), nil, done)
}

func (a *app) find(ctx context.Context, text string) error {
	return list(ctx, a, "/panel/discover", url.Values{"query": {text}}, "NUMBER\tTYPE\tTITLE\tYEAR\tSTANDING", func(f found) []any {
		standing := f.Status
		if f.InLibrary {
			standing = "in the library"
		}
		return []any{f.TMDB, kindOf(f.MediaType == tv), f.Title, orBlank(f.Year), standing}
	})
}

func (a *app) request(ctx context.Context, kind, id string) error {
	tmdb, err := number(id)
	if err != nil {
		return err
	}
	body := map[string]any{"mediaType": kind, "tmdbId": tmdb}
	switch {
	case kind == "series":
		body["mediaType"] = tv
	case kind != "movie" || a.seasons != "":
		return errUsage
	}
	if a.seasons != "" {
		var seasons []int
		for _, one := range strings.Split(a.seasons, ",") {
			n, err := number(strings.TrimSpace(one))
			if err != nil {
				return err
			}
			seasons = append(seasons, n)
		}
		body["seasons"] = seasons
	}
	return a.post(ctx, requestsPath, body, "Requested.")
}

func number(text string) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	return n, nil
}

func numbers(list []int) string {
	texts := make([]string, len(list))
	for i, n := range list {
		texts[i] = strconv.Itoa(n)
	}
	return strings.Join(texts, ",")
}
