package main

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	// askedTTL is how long the details of a requested title are used, and askedRetry how soon a
	// failed lookup is tried again. The list is read every few seconds.
	askedTTL   = 12 * time.Hour
	askedRetry = 10 * time.Minute
	// hurryRoom is how many new requests can wait for the search. The rest is picked up by its poll.
	hurryRoom = 16
)

// requestQueue connects the request queue to the Telegram search. What the search finds is copied
// to the channel and enters the library like any other post.
type requestQueue struct {
	queue  *seerrapi.Service
	titles *tmdb.Client // nil without a TMDB key
	hurry  chan tgsearch.Query
	log    *slog.Logger
	// ready reports that an account can search. Until then requests stay pending.
	ready func() bool
	// known is only used by the search, which runs one title at a time.
	known map[string]askedTitle
}

type askedTitle struct {
	tmdb.Title
	until time.Time
}

func newRequestQueue(queue *seerrapi.Service, titles *tmdb.Client, log *slog.Logger) *requestQueue {
	return &requestQueue{
		queue: queue, titles: titles, log: log, hurry: make(chan tgsearch.Query, hurryRoom),
		ready: func() bool { return false }, known: map[string]askedTitle{},
	}
}

func queryOf(r seerrapi.Request) tgsearch.Query {
	q := tgsearch.Query{
		TMDB: r.TMDB, Movie: r.Type == seerrapi.Movie, Title: r.Title, Year: r.Year, Request: true,
		Seasons: r.Wanted, Asked: r.Asked, Had: map[tgsearch.Episode]bool{},
	}
	for e := range r.Had {
		q.Had[tgsearch.Episode{Season: e.Season, Number: e.Number}] = true
	}
	for _, e := range r.Back {
		q.Back = append(q.Back, tgsearch.Episode{Season: e.Season, Number: e.Number})
	}
	q.Another = r.Another != nil
	for _, f := range r.Another {
		q.Held = append(q.Held, tgsearch.FileID(f))
	}
	return q
}

// search asks for a title to be looked for now. Without a running search it stays pending.
func (q *requestQueue) search(_ context.Context, r seerrapi.Request) {
	if !q.ready() {
		q.log.Warn("a request waits, no Telegram account can search yet", "tmdb", r.TMDB)
	}
	select {
	case q.hurry <- queryOf(r):
	default:
	}
}

// Queries lists the requests that are not in the library yet.
func (q *requestQueue) Queries(ctx context.Context) ([]tgsearch.Query, error) {
	if !q.ready() {
		return nil, nil
	}
	open, err := q.queue.Open(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]askedTitle{}
	out := make([]tgsearch.Query, 0, len(open))
	for _, r := range open {
		query := queryOf(r)
		t := q.details(ctx, query)
		known[query.Text()] = t
		describeQuery(&query, t.Title)
		if !r.Aired.IsZero() {
			// A new episode is what is waited for, not the first one of the series.
			query.Release = r.Aired
		} else if released, err := time.Parse(time.DateOnly, t.Date); err == nil {
			query.Release = released
		}
		out = append(out, query)
	}
	q.known = known // forgets the titles nobody waits for any more
	return out, nil
}

// describeQuery adds what TMDB knows about the title, which files are compared with.
func describeQuery(query *tgsearch.Query, t tmdb.Title) {
	if t.Name != "" {
		query.Title, query.Year = t.Name, tmdb.Year(t.Date)
	}
	if !strings.EqualFold(t.Original, query.Title) {
		query.AltTitle = t.Original
	}
	query.IMDb, query.Runtime = t.IMDb, t.Minutes
}

// details reads what the search compares files with. A failed lookup leaves them empty, and the
// title is then searched by its hashtag and stored name.
func (q *requestQueue) details(ctx context.Context, query tgsearch.Query) askedTitle {
	if t, ok := q.known[query.Text()]; ok && time.Now().Before(t.until) {
		return t
	}
	if q.titles == nil {
		return askedTitle{until: time.Now().Add(askedTTL)}
	}
	t, err := q.titles.Title(ctx, query.TMDB, !query.Movie)
	if err != nil {
		q.log.Warn("cannot read the details of a request", "tmdb", query.TMDB, "err", err)
		return askedTitle{until: time.Now().Add(askedRetry)}
	}
	return askedTitle{Title: t, until: time.Now().Add(askedTTL)}
}

// report writes the state of a search into the request.
func (q *requestQueue) report(ctx context.Context, query tgsearch.Query, o tgsearch.Outcome) {
	kind := seerrapi.TV
	if query.Movie {
		kind = seerrapi.Movie
	}
	status, message := requestState(o)
	if query.Another && o != tgsearch.Stopped {
		status, message = anotherState(o)
	}
	if err := q.queue.SetStatus(ctx, kind, query.TMDB, status, message); err != nil {
		q.log.Warn("cannot update a request", "tmdb", query.TMDB, "err", err)
	}
}

// anotherState is requestState for a film the library holds and another file is looked for. It goes
// on searching until one arrives.
func anotherState(o tgsearch.Outcome) (seerrapi.Status, string) {
	switch o {
	case tgsearch.Searching:
		return seerrapi.Searching, "Searching Telegram"
	case tgsearch.Copied, tgsearch.Have:
		return seerrapi.Searching, "Found another file. It is being added to the library"
	default:
		return seerrapi.Searching, "No other file yet. Kino keeps looking"
	}
}

// requestState says what an outcome means to the person who asked. Only the library itself makes a
// request available, because a copied file still has to be checked and named.
func requestState(o tgsearch.Outcome) (seerrapi.Status, string) {
	switch o {
	case tgsearch.Searching:
		return seerrapi.Searching, "Searching Telegram"
	case tgsearch.Copied:
		return seerrapi.Searching, "Found on Telegram. It is being added to the library"
	case tgsearch.Have:
		return seerrapi.Searching, "Already in the channel. It is being added to the library"
	case tgsearch.Missing:
		return seerrapi.Failed, "Not found on Telegram. Kino looks again later"
	case tgsearch.Unusable:
		return seerrapi.Failed, "Found on Telegram, but the library could not add the file. Kino looks again later"
	case tgsearch.LeftOut:
		return seerrapi.Failed, "Found on Telegram, but only in a quality your settings leave out. Kino looks again later"
	default:
		return seerrapi.Pending, "The search was interrupted. Kino tries again soon"
	}
}
