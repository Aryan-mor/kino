// Package seerrapi is Kino's own request queue. It speaks the part of the Seerr API that media apps
// need to discover and to request titles, so Fladder and Streamyfin use the address of Kino as
// their Seerr address, with no Seerr behind it. The desktop app manages the same queue.
package seerrapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

var (
	// ErrNoTMDB means there is no key, so titles cannot be looked up.
	ErrNoTMDB = errors.New("set TMDB_API_KEY to discover titles")

	errBadMedia   = errors.New("a request needs a media type, movie or tv, and a TMDB id")
	errBadSeasons = errors.New("the series has none of these seasons")
)

// Users signs people in. *jfapi.Server does, so the accounts are those of the media server.
type Users interface {
	SignIn(r *http.Request, name, password string, d jfapi.Device) (jfapi.User, string, error)
	StartCode(d jfapi.Device) (code, secret string, err error)
	CodeApproved(secret string) (bool, error)
	SignInWithCode(ctx context.Context, secret string) (jfapi.User, string, jfapi.Device, error)
}

// Library lists what is already there. *jfapi.Server does.
type Library interface {
	Titles(ctx context.Context) ([]jfapi.Title, error)
}

// Titles looks films and series up. *tmdb.Client does.
type Titles interface {
	Title(ctx context.Context, id int, series bool) (tmdb.Title, error)
	Season(ctx context.Context, series, number int) (tmdb.Season, error)
	Details(ctx context.Context, id int, series bool, language string) (tmdb.Details, error)
	DiscoverMovies(ctx context.Context, v tmdb.View) (tmdb.Page, error)
	DiscoverTV(ctx context.Context, v tmdb.View) (tmdb.Page, error)
	Trending(ctx context.Context, v tmdb.View) (tmdb.Page, error)
	TrendingMovies(ctx context.Context, v tmdb.View) (tmdb.Page, error)
	TrendingTV(ctx context.Context, v tmdb.View) (tmdb.Page, error)
	Search(ctx context.Context, text string, v tmdb.View) (tmdb.Page, error)
}

// Options configures the service.
type Options struct {
	// Accounts is the user database of the media server. The requests live in the same file.
	Accounts *jfapi.Store
	Users    Users
	Library  Library
	// Titles is nil without a TMDB key. Requests then still work, by id.
	Titles Titles
	// Events hears of every request that may be searched. It may be nil.
	Events *events.Bus
	Log    *slog.Logger
}

// Service is the request queue.
type Service struct {
	o      Options
	store  *store
	fulfil func(context.Context, Request)
}

// New opens the queue in the database of the media server.
func New(ctx context.Context, o Options) (*Service, error) {
	st, err := openStore(ctx, o.Accounts.DB())
	if err != nil {
		return nil, err
	}
	return &Service{o: o, store: st}, nil
}

// OnRequest sets what looks for a title once somebody asks for it. It runs in the background and
// reports back with SetStatus. Without it a request waits as pending. Call it before serving.
func (s *Service) OnRequest(fulfil func(context.Context, Request)) { s.fulfil = fulfil }

// NewRequest is what a person asks for. Without Seasons and with AllSeasons a series is requested
// as a whole. Title, Year and PosterPath are only used when TMDB does not answer.
type NewRequest struct {
	Type       MediaType
	TMDB       int
	Title      string
	Year       int
	PosterPath string
	Seasons    []int
	AllSeasons bool
	// Future says whether the seasons that come out later are added. Nil means so for a series that
	// is requested as a whole, and leaves a request that covers these seasons as it is.
	Future *bool
	// Again also gets removed episodes of a request that is still searched.
	Again bool
	// Another asks for one more file of a film the library holds, other than those it has. It
	// needs Again.
	Another bool
	// UserID is who asks. An administrator never waits for approval.
	UserID string
	Admin  bool
}

// Create adds a request, or adds to the one there is for the title, and starts looking for it.
func (s *Service) Create(ctx context.Context, n NewRequest) (Request, error) {
	if (n.Type != Movie && n.Type != TV) || n.TMDB <= 0 {
		return Request{}, errBadMedia
	}
	want := Request{
		Type: n.Type, TMDB: n.TMDB, Title: n.Title, Year: n.Year, PosterPath: n.PosterPath, RequestedBy: n.UserID,
	}
	if n.Type == TV && !n.AllSeasons {
		for _, number := range n.Seasons {
			if number < 0 {
				return Request{}, errBadSeasons
			}
			want.Seasons = append(want.Seasons, Season{Number: number})
		}
		if len(want.Seasons) == 0 {
			return Request{}, errBadSeasons
		}
		want.Seasons = mergeSeasons(want.Seasons, want.Seasons)
	}
	if err := s.lookUp(ctx, &want); err != nil {
		if errors.Is(err, tmdb.ErrNotFound) || errors.Is(err, errBadSeasons) {
			return Request{}, err
		}
		s.o.Log.Warn("a request is kept without its title", "tmdb", want.TMDB, "err", err)
	}
	how := asking{again: n.Again, whole: n.Type == TV && n.AllSeasons, future: n.Future}
	required, err := s.store.approvalRequired(ctx)
	if err != nil {
		return Request{}, err
	}
	how.approve = required && !n.Admin
	have, err := s.standing(ctx, want.key())
	if err != nil {
		return Request{}, err
	}
	asked := numbersOf(want.Seasons)
	back := have.request.back(asked)
	how.again = how.again || len(back) > 0
	if n.Another && n.Type == Movie && have.title != nil {
		how.another = have.title.Files
	}
	saved, fresh, err := s.store.save(ctx, want, how, func(seasons []Season) bool {
		// A film another file is looked for stays open, also when somebody asks for it once more.
		return have.request.Another == nil && have.follow.complete(have.title, seasons, s.today())
	})
	if err != nil {
		return Request{}, fmt.Errorf("keep the request: %w", err)
	}
	if fresh {
		saved.Asked, saved.Back = asked, back
		if !n.Again {
			s.approved(saved, n.UserID)
		}
		s.start(ctx, saved)
	}
	return saved, nil
}

// standing is what there is of a title: its files, its request and what is known about the series.
type standing struct {
	title   *jfapi.Title
	request Request
	follow  *follow
}

func (s *Service) standing(ctx context.Context, key mediaKey) (standing, error) {
	requests, err := s.Requests(ctx)
	if err != nil {
		return standing{}, err
	}
	titles, err := s.shelf(ctx)
	if err != nil {
		return standing{}, err
	}
	out := standing{title: titles[key]}
	i := slices.IndexFunc(requests, func(r Request) bool { return r.key() == key })
	if i < 0 {
		return out, nil
	}
	follows, err := s.store.follows(ctx)
	if err != nil {
		return standing{}, err
	}
	out.request, out.follow = requests[i], follows[requests[i].ID]
	return out, nil
}

// approved says that a request may be searched. Looking again for one is not a new approval.
func (s *Service) approved(r Request, userID string) {
	s.o.Events.Publish(events.Event{
		Name: events.RequestApproved, UserID: userID, TMDB: r.TMDB, Series: r.Type == TV, Title: r.Title,
	})
}

// start looks for a title. The search goes on after the answer is sent. A series is first compared
// with TMDB, so nothing is searched that did not air yet.
func (s *Service) start(ctx context.Context, r Request) {
	if s.fulfil == nil {
		return
	}
	go func(ctx context.Context) {
		now, err := s.compared(ctx, r)
		if err != nil {
			s.o.Log.Warn("a request is searched without its episodes", "tmdb", r.TMDB, "err", err)
			now = r
		}
		if !now.searched() {
			s.o.Log.Info("nothing of a request can be searched now", "tmdb", r.TMDB, "why", now.Message)
			return
		}
		now.Asked, now.Back = r.Asked, r.Back
		s.fulfil(ctx, now)
	}(context.WithoutCancel(ctx))
}

// compared reads a request again after a look at TMDB.
func (s *Service) compared(ctx context.Context, r Request) (Request, error) {
	have, err := s.standing(ctx, r.key())
	if err != nil {
		return Request{}, err
	}
	if err := s.check(ctx, have.request, have.follow); err != nil {
		return Request{}, err
	}
	have, err = s.standing(ctx, r.key())
	return have.request, err
}

// Again looks for everything a request lacks, removed files too.
func (s *Service) Again(ctx context.Context, id int64, userID string) (Request, error) {
	requests, err := s.Requests(ctx)
	if err != nil {
		return Request{}, err
	}
	i := slices.IndexFunc(requests, func(r Request) bool { return r.ID == id })
	if i < 0 {
		return Request{}, ErrNotFound
	}
	r := requests[i]
	s.o.Log.Info("a request is searched again by hand", "tmdb", r.TMDB, "title", r.Title)
	return s.Create(ctx, NewRequest{
		Type: r.Type, TMDB: r.TMDB, Seasons: numbersOf(r.Seasons), AllSeasons: len(r.Seasons) == 0,
		Future: &r.Future, Again: true, UserID: userID, Admin: true,
	})
}

// Decide approves or declines a request that waits for an administrator.
func (s *Service) Decide(ctx context.Context, id int64, approve bool) (Request, error) {
	requests, err := s.Requests(ctx)
	if err != nil {
		return Request{}, err
	}
	r, asked, changed, err := s.store.decide(ctx, id, approve)
	if err == nil && approve && changed && r.Status == Pending {
		r.Asked = asked
		if i := slices.IndexFunc(requests, func(r Request) bool { return r.ID == id }); i >= 0 {
			r.Back = requests[i].back(asked)
		}
		s.approved(r, r.RequestedBy)
		s.start(ctx, r)
	}
	return r, err
}

// lookUp names a request with what TMDB knows, and says how long its seasons are. Specials and
// seasons that have not been made yet are not part of a whole series.
func (s *Service) lookUp(ctx context.Context, r *Request) error {
	if s.o.Titles == nil {
		return nil
	}
	t, err := s.o.Titles.Title(ctx, r.TMDB, r.Type == TV)
	if err != nil {
		return err
	}
	r.Title, r.Year, r.PosterPath = t.Name, tmdb.Year(t.Date), t.Poster
	if r.Type != TV || len(t.Seasons) == 0 {
		return nil
	}
	whole := len(r.Seasons) == 0
	var seasons []Season
	for _, size := range t.Seasons {
		picked := slices.ContainsFunc(r.Seasons, func(p Season) bool { return p.Number == size.Number })
		if picked || (whole && size.Number > 0 && size.Episodes > 0) {
			seasons = append(seasons, Season{Number: size.Number, Episodes: size.Episodes})
		}
	}
	if len(seasons) == 0 && !whole {
		return errBadSeasons
	}
	r.Seasons = seasons
	return nil
}

// Requests lists every request, newest first, compared with the library.
func (s *Service) Requests(ctx context.Context) ([]Request, error) {
	requests, err := s.store.list(ctx)
	if err != nil {
		return nil, err
	}
	titles, err := s.shelf(ctx)
	if err != nil {
		return nil, err
	}
	follows, err := s.store.follows(ctx)
	if err != nil {
		return nil, err
	}
	for i := range requests {
		r := &requests[i]
		if err := s.settle(ctx, r, titles[r.key()], follows[r.ID]); err != nil {
			return nil, err
		}
	}
	return requests, nil
}

// Open lists the requests to search for, those that lack something that came out, oldest first.
func (s *Service) Open(ctx context.Context) ([]Request, error) {
	all, err := s.Requests(ctx)
	if err != nil {
		return nil, err
	}
	open := slices.DeleteFunc(all, func(r Request) bool { return !r.searched() })
	slices.Reverse(open)
	return open, nil
}

// Followed lists the requests that wait for files, newest first: those that lack something, and
// series with episodes to come. A filled one is not listed even when later seasons are on, because
// the daily check opens it again when such a season airs.
func (s *Service) Followed(ctx context.Context) ([]Request, error) {
	all, err := s.Requests(ctx)
	if err != nil {
		return nil, err
	}
	follows, err := s.store.follows(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r Request) bool {
		if r.Approval != "" {
			return true
		}
		return r.Status == Available && (r.Type != TV || !follows[r.ID].coming(r.Seasons, s.today()))
	}), nil
}

// searched reports that the search has something to do for a request.
func (r Request) searched() bool {
	return r.ID != 0 && r.Status != Available && r.Approval == "" && !r.unaired
}

// Wants reports whether somebody asked for a title. A declined request does not count. One that is
// already in the library does, because more episodes of a series may follow.
func (s *Service) Wants(ctx context.Context, tmdb int, series bool) (bool, error) {
	return s.store.wants(ctx, mediaKey{typeOf(series), tmdb})
}

// SetStatus records how far the search for a title is. A title that is in the library stays available.
func (s *Service) SetStatus(ctx context.Context, kind MediaType, id int, status Status, message string) error {
	return s.store.setStatus(ctx, mediaKey{kind, id}, status, message)
}

// Refresh names the requests TMDB could not name before, marks those that reached the library, and
// looks once a day for what is new about the requested series.
func (s *Service) Refresh(ctx context.Context) error {
	open, err := s.Open(ctx)
	if err != nil || s.o.Titles == nil {
		return err
	}
	for _, r := range open {
		if r.Title != "" {
			continue
		}
		if err := s.lookUp(ctx, &r); errors.Is(err, tmdb.ErrNotFound) || errors.Is(err, errBadSeasons) {
			continue
		} else if err != nil {
			return err
		}
		if err := s.store.describe(ctx, r); err != nil {
			return err
		}
	}
	return s.checkDue(ctx)
}
