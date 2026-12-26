package seerrapi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/Aryan-mor/kino/internal/jfapi"
)

const (
	defaultTake = 10
	maxTake     = 100
)

// requestStatus is Seerr's number for how far a request is.
type requestStatus int

const (
	requestPending   requestStatus = 1
	requestApproved  requestStatus = 2
	requestDeclined  requestStatus = 3
	requestFailed    requestStatus = 4
	requestCompleted requestStatus = 5
)

func (s Status) request() requestStatus {
	switch s {
	case Searching:
		return requestApproved
	case Failed:
		return requestFailed
	case Available:
		return requestCompleted
	case Declined:
		return requestDeclined
	default:
		return requestPending
	}
}

type requestSeasonDTO struct {
	ID           int           `json:"id"`
	SeasonNumber int           `json:"seasonNumber"`
	Status       requestStatus `json:"status"`
	CreatedAt    string        `json:"createdAt"`
	UpdatedAt    string        `json:"updatedAt"`
}

// requestDTO is Seerr's MediaRequest.
type requestDTO struct {
	ID            int64              `json:"id"`
	Status        requestStatus      `json:"status"`
	Type          MediaType          `json:"type"`
	Is4K          bool               `json:"is4k"`
	IsAutoRequest bool               `json:"isAutoRequest"`
	CreatedAt     string             `json:"createdAt"`
	UpdatedAt     string             `json:"updatedAt"`
	Media         *mediaDTO          `json:"media"`
	Seasons       []requestSeasonDTO `json:"seasons"`
	SeasonCount   int                `json:"seasonCount"`
	RequestedBy   *userDTO           `json:"requestedBy"`
	ModifiedBy    *userDTO           `json:"modifiedBy"`
	// These three are Kino's own: Seerr leaves the title to a second request, and has one number for
	// "waits for approval" and "not searched yet".
	Title string `json:"title,omitempty"`
	Year  int    `json:"year,omitempty"`
	State Status `json:"state"`
}

// deletedUser stands in for an account that is gone. Apps read the name without checking for one.
var deletedUser = userDTO{DisplayName: "Deleted user", UserType: userTypeJellyfin}

func (k *known) request(r *Request) requestDTO {
	by := k.people[r.RequestedBy]
	if by == nil {
		by = &deletedUser
	}
	out := requestDTO{
		ID: r.ID, Status: r.Status.request(), Type: r.Type, CreatedAt: stamp(r.Created), UpdatedAt: stamp(r.Updated),
		Media: k.plainMedia(r.key()), Seasons: []requestSeasonDTO{}, SeasonCount: len(r.Seasons), RequestedBy: by, ModifiedBy: by,
		Title: r.Title, Year: r.Year, State: r.Status,
	}
	for _, s := range r.Seasons {
		out.Seasons = append(out.Seasons, requestSeasonDTO{
			ID: s.Number, SeasonNumber: s.Number, Status: out.Status, CreatedAt: out.CreatedAt, UpdatedAt: out.UpdatedAt,
		})
	}
	return out
}

// seasonPick is a list of season numbers, or the word "all". Leaving it out also means all.
type seasonPick struct {
	all     bool
	numbers []int
}

// UnmarshalJSON reads either form.
func (p *seasonPick) UnmarshalJSON(raw []byte) error {
	*p = seasonPick{all: bytes.Equal(raw, []byte(`"all"`)) || bytes.Equal(raw, []byte("null"))}
	if p.all {
		return nil
	}
	return json.Unmarshal(raw, &p.numbers)
}

func (s *Service) handleCreate(w http.ResponseWriter, r *http.Request, me jfapi.User) {
	body := struct {
		MediaType MediaType  `json:"mediaType"`
		MediaID   int        `json:"mediaId"`
		Seasons   seasonPick `json:"seasons"`
	}{Seasons: seasonPick{all: true}}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeMessage(w, http.StatusBadRequest, "bad request")
		return
	}
	saved, err := s.Create(r.Context(), NewRequest{
		Type: body.MediaType, TMDB: body.MediaID, Seasons: body.Seasons.numbers, AllSeasons: body.Seasons.all, UserID: me.ID, Admin: me.Admin,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	known, err := s.known(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, known.request(&saved))
}

// filters are the lists an app can ask for. An unknown name lists everything.
var filters = map[string][]Status{
	"pending": {Pending, Waiting}, "approved": {Searching}, "processing": {Searching}, "available": {Available},
	"completed": {Available}, "failed": {Failed}, "unavailable": {Pending, Searching, Failed}, "declined": {Declined}, "deleted": {},
}

func (s *Service) handleRequests(w http.ResponseWriter, r *http.Request, _ jfapi.User) {
	known, err := s.known(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	wanted, filtered := filters[q.Get("filter")]
	var list []*Request
	for _, request := range known.requests {
		if !filtered || slices.Contains(wanted, request.Status) {
			list = append(list, request)
		}
	}
	sortRequests(list, q.Get("sort") == "modified", q.Get("sortDirection") == "asc")

	take := min(max(intOf(q.Get("take"), defaultTake), 1), maxTake)
	skip := min(max(intOf(q.Get("skip"), 0), 0), len(list))
	results := []requestDTO{}
	for _, request := range list[skip:min(skip+take, len(list))] {
		results = append(results, known.request(request))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pageInfo": map[string]int{"pages": (len(list) + take - 1) / take, "pageSize": take, "results": len(list), "page": skip/take + 1},
		"results":  results,
	})
}

// sortRequests puts the newest first, unless the oldest is asked for.
func sortRequests(list []*Request, modified, oldest bool) {
	slices.SortFunc(list, func(a, b *Request) int {
		order := b.Created.Compare(a.Created)
		if modified {
			order = b.Updated.Compare(a.Updated)
		}
		order = cmp.Or(order, cmp.Compare(b.ID, a.ID))
		if oldest {
			return -order
		}
		return order
	})
}

// Counts is how many requests there are.
type Counts struct {
	Total     int `json:"total"`
	Movie     int `json:"movie"`
	TV        int `json:"tv"`
	Pending   int `json:"pending"`
	Searching int `json:"searching"`
	Available int `json:"available"`
	Failed    int `json:"failed"`
	Waiting   int `json:"waiting"`
	Declined  int `json:"declined"`
}

func countOf(requests []Request) Counts {
	c := Counts{Total: len(requests)}
	for _, r := range requests {
		if r.Type == Movie {
			c.Movie++
		} else {
			c.TV++
		}
		switch r.Status {
		case Pending:
			c.Pending++
		case Searching:
			c.Searching++
		case Available:
			c.Available++
		case Failed:
			c.Failed++
		case Waiting:
			c.Waiting++
		case Declined:
			c.Declined++
		}
	}
	return c
}

func (s *Service) handleCount(w http.ResponseWriter, r *http.Request, _ jfapi.User) {
	requests, err := s.Requests(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	c := countOf(requests)
	writeJSON(w, http.StatusOK, map[string]int{
		"total": c.Total, "movie": c.Movie, "tv": c.TV, "pending": c.Pending + c.Waiting, "approved": c.Searching, "declined": c.Declined,
		"processing": c.Searching, "available": c.Available,
	})
}

func (s *Service) handleDecide(approve bool) userHandler {
	return func(w http.ResponseWriter, r *http.Request, me jfapi.User) {
		if !me.Admin {
			writeMessage(w, http.StatusForbidden, "only an administrator may approve or decline")
			return
		}
		saved, err := s.Decide(r.Context(), int64(intOf(r.PathValue("id"), 0)), approve)
		if err != nil {
			s.fail(w, err)
			return
		}
		known, err := s.known(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, known.request(&saved))
	}
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request, me jfapi.User) {
	request, err := s.store.get(r.Context(), int64(intOf(r.PathValue("id"), 0)))
	if err != nil {
		s.fail(w, err)
		return
	}
	if !me.Admin && request.RequestedBy != me.ID {
		writeMessage(w, http.StatusForbidden, "only an administrator may delete the request of somebody else")
		return
	}
	if err := s.store.delete(r.Context(), request.ID); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
