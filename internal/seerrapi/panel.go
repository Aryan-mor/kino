package seerrapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// Panel serves the queue and the connection details to the desktop app.
type Panel struct {
	Service *Service
	// URLs are the addresses this service answers on.
	URLs func() []string
	// Login gives the first account, empty once its file is gone. Requests then belong to the
	// oldest administrator. Only the paired desktop app sees the password, behind the panel code.
	Login func() jfapi.Login
	// Cache tells how many bytes of video are kept on disk, and how many may be.
	Cache func() (used, limit int64)
}

// Mount adds the routes under prefix, behind guard.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET "+prefix+"/kino-info", guard(p.handleInfo))
	mux.HandleFunc("GET "+prefix+"/requests", guard(p.handleList))
	mux.HandleFunc("POST "+prefix+"/requests", guard(p.handleCreate))
	mux.HandleFunc("DELETE "+prefix+"/requests/{id}", guard(p.handleDelete))
	mux.HandleFunc("POST "+prefix+"/requests/{id}/approve", guard(p.handleDecide(true)))
	mux.HandleFunc("POST "+prefix+"/requests/{id}/decline", guard(p.handleDecide(false)))
	mux.HandleFunc("POST "+prefix+"/requests/approval", guard(p.handleApproval))
	mux.HandleFunc("POST "+prefix+"/requests/{id}/again", guard(p.handleAgain))
	mux.HandleFunc("POST "+prefix+"/requests/{id}/future", guard(p.handleFuture))
	mux.HandleFunc("POST "+prefix+"/movies/{tmdb}/another", guard(p.handleAnother))
	mux.HandleFunc("GET "+prefix+"/discover", guard(p.handleDiscover))
	mux.HandleFunc("GET "+prefix+"/shows/{tmdb}/seasons", guard(p.handleSeasons))
}

func (p *Panel) fail(w http.ResponseWriter, err error) {
	code, message := p.Service.explain(err)
	if code == http.StatusBadGateway {
		// The app takes 502 for a service that is away, and would hide the message.
		code = http.StatusInternalServerError
	}
	writeJSON(w, code, map[string]string{"error": message})
}

type infoView struct {
	Standalone     bool        `json:"standalone"`
	LocalURL       string      `json:"localUrl"`
	LANURLs        []string    `json:"lanUrls"`
	AdminID        string      `json:"adminId"`
	AdminUsername  string      `json:"adminUsername"`
	AdminPassword  string      `json:"adminPassword"`
	TMDBConfigured bool        `json:"tmdbConfigured"`
	Library        LibrarySize `json:"library"`
	Requests       Counts      `json:"requests"`
	Cache          cacheView   `json:"cache"`
}

type cacheView struct {
	UsedBytes  int64 `json:"usedBytes"`
	LimitBytes int64 `json:"limitBytes"`
}

// LibrarySize is how much is in the library.
type LibrarySize struct {
	Movies   int `json:"movies"`
	Shows    int `json:"shows"`
	Episodes int `json:"episodes"`
}

func (p *Panel) handleInfo(w http.ResponseWriter, r *http.Request) {
	view, err := p.info(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (p *Panel) info(ctx context.Context) (infoView, error) {
	view := infoView{Standalone: true, LANURLs: []string{}, TMDBConfigured: p.Service.o.Titles != nil}
	if p.URLs != nil {
		view.LocalURL, view.LANURLs = splitURLs(p.URLs())
	}
	if p.Cache != nil {
		view.Cache.UsedBytes, view.Cache.LimitBytes = p.Cache()
	}
	admin, err := p.admin(ctx)
	if err != nil {
		return infoView{}, err
	}
	view.AdminID, view.AdminUsername = admin.ID, admin.Name
	if login := p.Login(); login.User == admin.Name {
		view.AdminPassword = login.Password
	}
	view.Library, view.Requests, err = p.Service.Totals(ctx)
	return view, err
}

// Totals counts what is in the library and what was asked for.
func (s *Service) Totals(ctx context.Context) (LibrarySize, Counts, error) {
	titles, err := s.o.Library.Titles(ctx)
	if err != nil {
		return LibrarySize{}, Counts{}, err
	}
	var size LibrarySize
	for _, t := range titles {
		if !t.Series {
			size.Movies++
			continue
		}
		size.Shows++
		for _, season := range t.Seasons {
			size.Episodes += season.Have
		}
	}
	requests, err := s.Requests(ctx)
	return size, countOf(requests), err
}

// splitURLs tells the address for this computer from those for other devices.
func splitURLs(urls []string) (local string, lan []string) {
	lan = []string{}
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if host := u.Hostname(); host == "localhost" || host == "127.0.0.1" || host == "::1" {
			local = raw
			continue
		}
		lan = append(lan, raw)
	}
	return local, lan
}

// admin is the account that requests from the desktop app belong to.
func (p *Panel) admin(ctx context.Context) (jfapi.User, error) {
	users, err := p.Service.o.Accounts.Users(ctx)
	if err != nil {
		return jfapi.User{}, err
	}
	var first jfapi.User
	name := p.Login().User
	for _, u := range users {
		if u.Name == name {
			return u, nil
		}
		if u.Admin && first.ID == "" {
			first = u
		}
	}
	return first, nil
}

type requestView struct {
	ID            int64     `json:"id"`
	MediaType     MediaType `json:"mediaType"`
	TMDB          int       `json:"tmdbId"`
	Title         string    `json:"title"`
	Year          int       `json:"year,omitempty"`
	PosterPath    string    `json:"posterPath,omitempty"`
	Seasons       []int     `json:"seasons"`
	Status        Status    `json:"status"`
	StatusMessage string    `json:"statusMessage,omitempty"`
	RequestedBy   string    `json:"requestedBy,omitempty"`
	CreatedAt     string    `json:"createdAt"`
	UpdatedAt     string    `json:"updatedAt"`
	// Future adds the seasons that come out later.
	Future bool `json:"future"`
	// Missing episodes aired and are searched. Removed ones were in the library, and are only
	// searched when somebody asks again. Gone says that files are not there any more, also of a film.
	Missing    []Episode `json:"missing"`
	Removed    []Episode `json:"removed"`
	Gone       bool      `json:"gone"`
	NewSeasons []int     `json:"newSeasons"`
}

// views shows requests with the names of the people who made them.
func (p *Panel) views(ctx context.Context, requests ...Request) ([]requestView, error) {
	users, err := p.Service.o.Accounts.Users(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, u := range users {
		names[u.ID] = u.Name
	}
	out := []requestView{}
	for _, r := range requests {
		seasons := []int{}
		for _, s := range r.Seasons {
			seasons = append(seasons, s.Number)
		}
		out = append(out, requestView{
			ID: r.ID, MediaType: r.Type, TMDB: r.TMDB, Title: r.Title, Year: r.Year, PosterPath: r.PosterPath, Seasons: seasons,
			Status: r.Status, StatusMessage: r.Message, RequestedBy: names[r.RequestedBy], CreatedAt: stamp(r.Created), UpdatedAt: stamp(r.Updated),
			Future: r.Future, Missing: append([]Episode{}, r.Missing...), Removed: append([]Episode{}, r.Removed...), Gone: r.Gone,
			NewSeasons: numbers(r.NewSeasons),
		})
	}
	return out, nil
}

func (p *Panel) handleList(w http.ResponseWriter, r *http.Request) {
	requests, err := p.Service.Requests(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	items, err := p.views(r.Context(), requests...)
	if err != nil {
		p.fail(w, err)
		return
	}
	required, err := p.Service.store.approvalRequired(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": countOf(requests), "approvalRequired": required})
}

func (p *Panel) handleApproval(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Required *bool `json:"required"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil || body.Required == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	if err := p.Service.store.requireApproval(r.Context(), *body.Required); err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) handleDecide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := p.Service.Decide(r.Context(), int64(intOf(r.PathValue("id"), 0)), approve); err != nil {
			p.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (p *Panel) handleCreate(w http.ResponseWriter, r *http.Request) {
	body := struct {
		MediaType  MediaType  `json:"mediaType"`
		TMDB       int        `json:"tmdbId"`
		Title      string     `json:"title"`
		Year       int        `json:"year"`
		PosterPath string     `json:"posterPath"`
		Seasons    seasonPick `json:"seasons"`
		Future     *bool      `json:"future"`
	}{Seasons: seasonPick{all: true}}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	admin, err := p.admin(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	saved, err := p.Service.Create(r.Context(), NewRequest{
		Type: body.MediaType, TMDB: body.TMDB, Title: body.Title, Year: body.Year, PosterPath: body.PosterPath,
		Seasons: body.Seasons.numbers, AllSeasons: body.Seasons.all, Future: body.Future, UserID: admin.ID, Admin: true,
	})
	if err != nil {
		p.fail(w, err)
		return
	}
	items, err := p.views(r.Context(), saved)
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, items[0])
}

// handleAgain searches again for everything a request lacks, removed files too.
func (p *Panel) handleAgain(w http.ResponseWriter, r *http.Request) {
	admin, err := p.admin(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	if _, err := p.Service.Again(r.Context(), int64(intOf(r.PathValue("id"), 0)), admin.ID); err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleAnother looks for one more file of a film that is in the library.
func (p *Panel) handleAnother(w http.ResponseWriter, r *http.Request) {
	admin, err := p.admin(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	if _, err := p.Service.Another(r.Context(), intOf(r.PathValue("tmdb"), 0), admin.ID); err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleFuture turns the seasons that come out later on or off.
func (p *Panel) handleFuture(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Future *bool `json:"future"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil || body.Future == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	if err := p.Service.store.follow(r.Context(), int64(intOf(r.PathValue("id"), 0)), *body.Future); err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type seasonView struct {
	Number   int `json:"number"`
	Episodes int `json:"episodes"`
	// Have is how many episodes are in the library.
	Have      int  `json:"have"`
	Requested bool `json:"requested"`
}

// handleSeasons lists the seasons of a series that can be requested.
func (p *Panel) handleSeasons(w http.ResponseWriter, r *http.Request) {
	if p.Service.o.Titles == nil {
		p.fail(w, ErrNoTMDB)
		return
	}
	key := mediaKey{TV, intOf(r.PathValue("tmdb"), 0)}
	title, err := p.Service.o.Titles.Title(r.Context(), key.tmdb, true)
	if err != nil {
		p.fail(w, fromTMDB(err))
		return
	}
	have, err := p.Service.standing(r.Context(), key)
	if err != nil {
		p.fail(w, err)
		return
	}
	requested, items := numbersOf(have.request.Seasons), []seasonView{}
	for _, season := range title.Seasons {
		if season.Number == 0 || season.Episodes == 0 {
			continue
		}
		items = append(items, seasonView{
			Number: season.Number, Episodes: season.Episodes, Have: len(inLibrary(have.title, []Season{{Number: season.Number}})),
			Requested: slices.Contains(requested, season.Number),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "requested": have.request.ID != 0, "future": have.request.Future})
}

func (p *Panel) handleDelete(w http.ResponseWriter, r *http.Request) {
	if err := p.Service.store.delete(r.Context(), int64(intOf(r.PathValue("id"), 0))); err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type discoverView struct {
	MediaType  MediaType `json:"mediaType"`
	TMDB       int       `json:"tmdbId"`
	Title      string    `json:"title"`
	Year       int       `json:"year,omitempty"`
	Overview   string    `json:"overview,omitempty"`
	PosterPath string    `json:"posterPath,omitempty"`
	Rating     float64   `json:"rating,omitempty"`
	InLibrary  bool      `json:"inLibrary"`
	// Partial is a series that lacks episodes.
	Partial bool `json:"partial"`
	// RequestStatus is empty when nobody asked, or when the files of an old request are gone.
	RequestStatus Status `json:"requestStatus,omitempty"`
	// NewSeason is a requested series with a season the request does not include.
	NewSeason bool `json:"newSeason"`
}

func (p *Panel) handleDiscover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := MediaType(q.Get("type"))
	page, err := p.browse(r.Context(), q.Get("query"), kind, q.Get("list") == "trending", viewOf(r))
	if err != nil {
		p.fail(w, err)
		return
	}
	requests, err := p.Service.Requests(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	titles, err := p.Service.shelf(r.Context())
	if err != nil {
		p.fail(w, err)
		return
	}
	asked := map[mediaKey]Request{}
	for _, request := range requests {
		asked[request.key()] = request
	}
	items := []discoverView{}
	for _, e := range page.Results {
		key := mediaKey{typeOf(e.Series()), e.ID}
		if (kind == Movie || kind == TV) && key.kind != kind {
			continue
		}
		in, status := held(titles[key]), asked[key].Status
		if in == statusUnknown && status == Available {
			status = ""
		}
		items = append(items, discoverView{
			MediaType: key.kind, TMDB: e.ID, Title: e.Label(), Year: e.Year(), Overview: e.Overview, PosterPath: e.Poster,
			Rating: e.Rating, InLibrary: in != statusUnknown, Partial: in == statusPartial, RequestStatus: status,
			NewSeason: len(asked[key].NewSeasons) > 0,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page.Page, "pages": page.TotalPages})
}

// browse searches for a text. Without one it lists what is popular.
func (p *Panel) browse(ctx context.Context, text string, kind MediaType, trending bool, v tmdb.View) (tmdb.Page, error) {
	titles := p.Service.o.Titles
	if titles == nil {
		return tmdb.Page{}, ErrNoTMDB
	}
	list := titles.Trending
	switch {
	case text != "":
		list = func(ctx context.Context, v tmdb.View) (tmdb.Page, error) { return titles.Search(ctx, text, v) }
	case kind == Movie && trending:
		list = titles.TrendingMovies
	case kind == TV && trending:
		list = titles.TrendingTV
	case kind == Movie:
		list = titles.DiscoverMovies
	case kind == TV:
		list = titles.DiscoverTV
	}
	page, err := list(ctx, v)
	return page, fromTMDB(err)
}
