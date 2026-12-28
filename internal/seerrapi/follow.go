package seerrapi

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	// checkEvery is how often TMDB is asked what is new about a requested series, and checkRetry how
	// soon a check that failed is tried again.
	checkEvery = 24 * time.Hour
	checkRetry = time.Hour

	notAired = "Not aired yet. Kino searches once it is"
)

// Episode is one episode of a series.
type Episode struct {
	Season int `json:"season"`
	Number int `json:"episode"`
}

// Progress is how a request compares with the library now.
type Progress struct {
	// Missing are the episodes that aired and never were in the library. They are searched.
	Missing []Episode
	// Removed are the episodes that were in the library and are gone. Somebody may have removed them
	// on purpose, so they are only searched when a person asks again.
	Removed []Episode
	// Gone means files are no longer there: Removed episodes, or the film.
	Gone bool
	// NewSeasons are on TMDB and not part of the request.
	NewSeasons []int
	// Wanted are the seasons to search. None means every one.
	Wanted []int
	// Had are the episodes that are or were in the library. The search leaves them out.
	Had map[Episode]bool
	// Aired is when the newest of the Missing came out. It is zero when that is not known.
	Aired time.Time
	// Asked are the seasons a person just asked for. None means every one.
	Asked []int
	// Back are the Removed episodes among them.
	Back []Episode

	unaired bool
}

// back lists the removed episodes of the asked seasons. No seasons means all.
func (r Request) back(asked []int) []Episode {
	return slices.DeleteFunc(slices.Clone(r.Removed), func(e Episode) bool {
		return len(asked) > 0 && !slices.Contains(asked, e.Season)
	})
}

// listedSeason is a season as TMDB lists it. Episodes is only read for requested seasons.
type listedSeason struct {
	Number   int             `json:"number"`
	Count    int             `json:"count"`
	Date     string          `json:"date,omitempty"`
	Episodes []listedEpisode `json:"episodes,omitempty"`
}

type listedEpisode struct {
	Number int    `json:"number"`
	Date   string `json:"date,omitempty"`
}

// aired lists the episodes that came out by a day. One without a date counts when a later one came
// out, or when no episode has a date and the season itself started.
func (l listedSeason) aired(today string) []listedEpisode {
	out := func(date string) bool { return date != "" && date <= today }
	if !slices.ContainsFunc(l.Episodes, func(e listedEpisode) bool { return e.Date != "" }) {
		if out(l.Date) {
			return l.Episodes
		}
		return nil
	}
	last := -1
	for i, e := range l.Episodes {
		if out(e.Date) {
			last = i
		}
	}
	return slices.DeleteFunc(slices.Clone(l.Episodes[:last+1]), func(e listedEpisode) bool { return e.Date > today })
}

// starts is the day of the first episode, or "" when it is not known.
func (l listedSeason) starts() string {
	first := ""
	for _, e := range l.Episodes {
		if e.Date != "" && (first == "" || e.Date < first) {
			first = e.Date
		}
	}
	return cmp.Or(first, l.Date)
}

// known reports that the episodes of the season were read. A season without any is known too.
func (l listedSeason) known() bool { return l.Count == 0 || len(l.Episodes) > 0 }

// missing lists the episodes that aired and never were in the library.
func (l listedSeason) missing(had map[Episode]bool, today string) []listedEpisode {
	aired := l.aired(today)
	held, other := 0, false
	for e := range had {
		if e.Season != l.Number {
			continue
		}
		held++
		other = other || !slices.ContainsFunc(l.Episodes, func(x listedEpisode) bool { return x.Number == e.Number })
	}
	// Files can be numbered from 1 where TMDB counts on from the season before. Then only the count tells.
	if other && held >= len(aired) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(aired), func(e listedEpisode) bool { return had[Episode{l.Number, e.Number}] })
}

func (s *Service) today() string { return s.store.now().UTC().Format(time.DateOnly) }

func (f *follow) season(number int) (listedSeason, bool) {
	if f == nil {
		return listedSeason{}, false
	}
	i := slices.IndexFunc(f.seasons, func(l listedSeason) bool { return l.Number == number })
	if i < 0 || !f.seasons[i].known() {
		return listedSeason{}, false
	}
	return f.seasons[i], true
}

// coming reports that episodes of these seasons did not air yet.
func (f *follow) coming(seasons []Season, today string) bool {
	return slices.ContainsFunc(numbersOf(seasons), func(number int) bool {
		listed, ok := f.season(number)
		return ok && len(listed.aired(today)) < listed.Count
	})
}

// complete reports that nothing that aired is missing from these seasons. Every one of them must
// have something, because a season that did not air yet still has to be followed.
func (f *follow) complete(t *jfapi.Title, seasons []Season, today string) bool {
	if f == nil || len(seasons) == 0 {
		return holds(t, seasons)
	}
	for _, season := range seasons {
		listed, ok := f.season(season.Number)
		if !ok {
			if !holds(t, []Season{season}) {
				return false
			}
			continue
		}
		some := false
		for e := range f.had {
			some = some || e.Season == season.Number
		}
		if !some || len(listed.missing(f.had, today)) > 0 {
			return false
		}
	}
	return true
}

// inLibrary lists the episodes of the requested seasons that are there.
func inLibrary(t *jfapi.Title, seasons []Season) []Episode {
	var out []Episode
	if t == nil {
		return nil
	}
	for _, have := range t.Seasons {
		if !slices.Contains(numbersOf(seasons), have.Number) {
			continue
		}
		for _, number := range have.Episodes {
			out = append(out, Episode{have.Number, number})
		}
	}
	return out
}

// settle works out how far a request is, and stores what changed: files that arrived, however they
// got there, finish it, and an episode that aired since opens it again.
func (s *Service) settle(ctx context.Context, r *Request, t *jfapi.Title, f *follow) error {
	if r.Another != nil {
		return s.settleAnother(ctx, r, t)
	}
	if r.Type == Movie || f == nil || len(f.seasons) == 0 || len(r.Seasons) == 0 {
		r.Wanted = numbersOf(r.Seasons)
		if r.Status != Available && holds(t, r.Seasons) {
			return s.finish(ctx, r)
		}
		r.Gone = r.Status == Available && held(t) == statusUnknown
		return nil
	}
	there := inLibrary(t, r.Seasons)
	added := slices.DeleteFunc(slices.Clone(there), func(e Episode) bool { return f.had[e] })
	if err := s.store.remember(ctx, r.ID, added); err != nil {
		return err
	}
	for _, e := range added {
		f.had[e] = true
	}
	r.Had = f.had
	unsure := s.compare(r, t, f)
	for e := range f.had {
		if slices.Contains(numbersOf(r.Seasons), e.Season) && !slices.Contains(there, e) {
			r.Removed = append(r.Removed, e)
		}
	}
	slices.SortFunc(r.Removed, compareEpisodes)
	r.Gone = len(r.Removed) > 0
	switch {
	case len(r.Missing) > 0:
		if r.Status == Available {
			return s.reopen(ctx, r)
		}
	case unsure:
	case len(there) == 0 && !r.Gone:
		r.unaired = true
		if r.Approval == "" {
			r.Status, r.Message = Pending, notAired
		}
	case r.Status != Available && (r.Approval == "" || !r.Gone):
		return s.finish(ctx, r)
	}
	return nil
}

// compare finds the missing episodes and the seasons that are not part of the request. unsure
// reports a season whose episodes TMDB did not list and whose count is not reached.
func (s *Service) compare(r *Request, t *jfapi.Title, f *follow) (unsure bool) {
	for _, season := range r.Seasons {
		listed, ok := f.season(season.Number)
		if !ok {
			if !holds(t, []Season{season}) {
				unsure = true
				r.Wanted = append(r.Wanted, season.Number)
			}
			continue
		}
		missing := listed.missing(f.had, s.today())
		if len(missing) > 0 {
			r.Wanted = append(r.Wanted, season.Number)
		}
		for _, e := range missing {
			r.Missing = append(r.Missing, Episode{season.Number, e.Number})
			if day, err := time.Parse(time.DateOnly, e.Date); err == nil && day.After(r.Aired) {
				r.Aired = day
			}
		}
	}
	for _, listed := range f.seasons {
		if listed.Number > 0 && listed.Count > 0 && !slices.Contains(numbersOf(r.Seasons), listed.Number) {
			r.NewSeasons = append(r.NewSeasons, listed.Number)
		}
	}
	return unsure
}

func compareEpisodes(a, b Episode) int {
	if a.Season != b.Season {
		return a.Season - b.Season
	}
	return a.Number - b.Number
}

func (s *Service) finish(ctx context.Context, r *Request) error {
	r.Status, r.Message = Available, ""
	return s.store.setStatus(ctx, r.key(), Available, "")
}

func (s *Service) reopen(ctx context.Context, r *Request) error {
	r.Status, r.Message = Pending, ""
	if r.Approval != "" {
		r.Status = r.Approval
	}
	return s.store.reopen(ctx, r.ID)
}

// check asks TMDB what is new about a series: the dates of its episodes, and seasons that came out.
func (s *Service) check(ctx context.Context, r Request, f *follow) error {
	if r.Type != TV || s.o.Titles == nil {
		return nil
	}
	if f == nil {
		f = &follow{}
	}
	t, err := s.o.Titles.Title(ctx, r.TMDB, true)
	if err != nil {
		return err
	}
	have, whole, newest := numbersOf(r.Seasons), len(r.Seasons) == 0, 0
	for _, number := range have {
		newest = max(newest, number)
	}
	l := learned{}
	for _, size := range t.Seasons {
		listed := listedSeason{Number: size.Number, Count: size.Episodes}
		asked := slices.Contains(have, size.Number) || (whole && size.Number > 0 && size.Episodes > 0)
		later := r.Future && !whole && size.Number > newest && size.Episodes > 0
		if asked || later {
			if listed, err = s.listed(ctx, r.TMDB, size, f); err != nil {
				return err
			}
		}
		l.seasons = append(l.seasons, listed)
		// A season that was out before is one the person could have picked, and did not.
		later = later && len(listed.aired(s.today())) > 0 && listed.starts() >= r.futureSince.Format(time.DateOnly)
		if asked || later {
			l.wanted = append(l.wanted, Season{Number: size.Number, Episodes: size.Episodes})
		}
	}
	if r.Status == Available && len(f.seasons) == 0 {
		if l.had, err = s.hadBefore(ctx, r, l.seasons); err != nil {
			return err
		}
	}
	if l.approve, err = s.mustApprove(ctx, r.RequestedBy); err != nil {
		return err
	}
	return s.store.learn(ctx, r.ID, l)
}

// listed reads the episodes of a season, unless all of them aired by the last look.
func (s *Service) listed(ctx context.Context, series int, size tmdb.SeasonSize, f *follow) (listedSeason, error) {
	if old, ok := f.season(size.Number); ok && old.Count == size.Episodes && len(old.aired(s.today())) == size.Episodes {
		return old, nil
	}
	out := listedSeason{Number: size.Number, Count: size.Episodes}
	season, err := s.o.Titles.Season(ctx, series, size.Number)
	if errors.Is(err, tmdb.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Date = season.Date
	for _, e := range season.Episodes {
		out.Episodes = append(out.Episodes, listedEpisode{Number: e.Number, Date: e.Date})
	}
	return out, nil
}

// hadBefore lists the episodes a request that is available must have had. Requests from before Kino
// kept a list of them only say how many.
func (s *Service) hadBefore(ctx context.Context, r Request, seasons []listedSeason) ([]Episode, error) {
	titles, err := s.shelf(ctx)
	if err != nil {
		return nil, err
	}
	var out []Episode
	for _, season := range r.Seasons {
		i := slices.IndexFunc(seasons, func(l listedSeason) bool { return l.Number == season.Number })
		if i < 0 || len(inLibrary(titles[r.key()], []Season{season})) >= season.Episodes {
			continue
		}
		for _, e := range seasons[i].Episodes[:min(season.Episodes, len(seasons[i].Episodes))] {
			out = append(out, Episode{season.Number, e.Number})
		}
	}
	return out, nil
}

// mustApprove reports that what a user adds waits for an administrator.
func (s *Service) mustApprove(ctx context.Context, userID string) (bool, error) {
	required, err := s.store.approvalRequired(ctx)
	if err != nil || !required {
		return false, err
	}
	users, err := s.o.Accounts.Users(ctx)
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(users, func(u jfapi.User) bool { return u.ID == userID && u.Admin }), nil
}

// checkDue asks TMDB about the series that were not looked at for a day. One that fails waits an
// hour, so it does not keep the others from their turn.
func (s *Service) checkDue(ctx context.Context) error {
	requests, err := s.Requests(ctx)
	if err != nil {
		return err
	}
	follows, err := s.store.follows(ctx)
	if err != nil {
		return err
	}
	now := s.store.now()
	for _, r := range requests {
		f := follows[r.ID]
		// Seasons of the library that wait for approval look available. A new episode has to show that.
		undecided := r.Status == Waiting || r.Status == Declined
		if r.Type != TV || undecided || (f != nil && now.Sub(f.checked) < checkEvery) {
			continue
		}
		if err := s.check(ctx, r, f); err != nil {
			return errors.Join(err, s.store.checked(ctx, r.ID, now.Add(checkRetry-checkEvery)))
		}
	}
	return nil
}
