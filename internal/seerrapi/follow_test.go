package seerrapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
)

const followDay = "2026-03-10"

// followRig is a rig on a fixed day, with TMDB pages for New Show.
type followRig struct {
	*rig
	now      time.Time
	searched chan Request
}

func newFollowRig(t *testing.T) *followRig {
	t.Helper()
	now, err := time.Parse(time.DateOnly, followDay)
	if err != nil {
		t.Fatal(err)
	}
	f := &followRig{rig: newRig(t, true), now: now, searched: make(chan Request, 20)}
	f.service.store.now = func() time.Time { return f.now }
	f.service.OnRequest(func(_ context.Context, r Request) { f.searched <- r })
	return f
}

// lists makes TMDB list New Show with these seasons, each given by the air dates of its episodes.
func (f *followRig) lists(seasons ...[]string) {
	f.tmdb.mu.Lock()
	defer f.tmdb.mu.Unlock()
	f.tmdb.pages = map[string]string{}
	var sizes []string
	for i, dates := range seasons {
		sizes = append(sizes, fmt.Sprintf(`{"season_number":%d,"episode_count":%d}`, i+1, len(dates)))
		var episodes []string
		for j, date := range dates {
			episodes = append(episodes, fmt.Sprintf(`{"episode_number":%d,"air_date":%q}`, j+1, date))
		}
		f.tmdb.pages[fmt.Sprintf("/tv/700/season/%d", i+1)] = `{"episodes":[` + strings.Join(episodes, ",") + `]}`
	}
	f.tmdb.pages["/tv/700"] = `{"id":700,"name":"New Show","first_air_date":"2024-01-01","seasons":[` + strings.Join(sizes, ",") + `]}`
}

func episodePath(season, number int) string {
	return fmt.Sprintf("Shows/New Show (2024) [tmdbid-700]/Season %02d/New Show S%02dE%02d.strm", season, season, number)
}

func (f *followRig) arrives(season int, numbers ...int) {
	f.Helper()
	for _, n := range numbers {
		f.add(episodePath(season, n))
	}
}

func (f *followRig) removed(season, number int) {
	f.Helper()
	files, err := f.cat.All(f.Context())
	if err != nil {
		f.Fatal(err)
	}
	i := slices.IndexFunc(files, func(file media.File) bool { return file.RelPath == episodePath(season, number) })
	if i < 0 {
		f.Fatalf("no file for season %d episode %d", season, number)
	}
	if err := f.cat.Delete(f.Context(), files[i].MessageID); err != nil {
		f.Fatal(err)
	}
}

func (f *followRig) refresh() {
	f.Helper()
	if err := f.service.Refresh(f.Context()); err != nil {
		f.Fatal(err)
	}
}

func (f *followRig) tomorrow() { f.now = f.now.Add(checkEvery) }

func (f *followRig) only() Request {
	f.Helper()
	all, err := f.service.Requests(f.Context())
	if err != nil || len(all) != 1 {
		f.Fatalf("requests = %+v, %v", all, err)
	}
	return all[0]
}

// want checks the request, and that the search is asked for the missing episodes and nothing else.
func (f *followRig) want(what string, status Status, missing, removed string) Request {
	f.Helper()
	r := f.only()
	if got := codes(r.Missing); r.Status != status || got != missing || codes(r.Removed) != removed {
		f.Errorf("%s: %s, missing %q, removed %q; want %s, %q, %q", what, r.Status, got, codes(r.Removed), status, missing, removed)
	}
	open, err := f.service.Open(f.Context())
	if err != nil {
		f.Fatal(err)
	}
	if searched := len(open) == 1; searched != (missing != "" && r.Approval == "") {
		f.Errorf("%s: searched = %v", what, searched)
	}
	return r
}

func codes(list []Episode) string {
	var out []string
	for _, e := range list {
		out = append(out, fmt.Sprintf("%dx%d", e.Season, e.Number))
	}
	return strings.Join(out, " ")
}

func (f *followRig) next() Request {
	f.Helper()
	select {
	case r := <-f.searched:
		return r
	case <-time.After(5 * time.Second):
		f.Fatal("nothing was searched")
		return Request{}
	}
}

func TestAFinishedSeriesGetsTheEpisodesThatAirLater(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2026-03-01", "2026-03-08", "2026-03-11", ""})
	f.signIn(adminName).request(`{"mediaType":"tv","mediaId":700}`)
	if r := f.next(); codes(r.Missing) != "1x1 1x2" {
		t.Errorf("searched for %q", codes(r.Missing))
	}
	f.arrives(1, 1, 2)
	f.want("all that aired is there", Available, "", "")
	f.now = f.now.AddDate(0, 0, 1)
	r := f.want("the next episode airs", Pending, "1x3", "")
	if r.Aired.Format(time.DateOnly) != "2026-03-11" || !slices.Equal(r.Wanted, []int{1}) {
		t.Errorf("aired %v, wanted %v", r.Aired, r.Wanted)
	}
	f.arrives(1, 3)
	f.want("it arrives", Available, "", "")

	f.lists([]string{"2026-03-01", "2026-03-08", "2026-03-11", "2026-03-12", "2026-03-12"})
	f.refresh()
	f.want("before the daily check", Available, "", "")
	f.tomorrow()
	f.refresh()
	f.want("after it", Pending, "1x4 1x5", "")
}

// A series stays followed while episodes are to come, though nothing of it is missing now.
func TestASeriesWithEpisodesToComeIsFollowed(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2026-03-01", "2026-03-20"})
	f.signIn(adminName).request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`)
	f.next()
	f.arrives(1, 1)
	f.want("all that aired is there", Available, "", "")
	followed := func() int {
		t.Helper()
		requests, err := f.service.Followed(f.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(requests)
	}
	if n := followed(); n != 1 {
		t.Fatalf("followed %d with an episode to come", n)
	}
	f.now = f.now.AddDate(0, 0, 20)
	f.arrives(1, 2)
	f.want("the last one arrived", Available, "", "")
	if n := followed(); n != 0 {
		t.Fatalf("followed %d with nothing to come", n)
	}

	// With later seasons on, it is let go until one airs.
	if err := f.service.store.follow(f.Context(), f.only().ID, true); err != nil {
		t.Fatal(err)
	}
	f.refresh()
	if n := followed(); n != 0 {
		t.Fatalf("followed %d while no later season is out", n)
	}
	f.lists([]string{"2026-03-01", "2026-03-20"}, []string{f.now.AddDate(0, 0, 1).Format(time.DateOnly)})
	f.tomorrow()
	f.refresh()
	if n := followed(); n != 1 {
		t.Fatalf("followed %d after a later season aired", n)
	}
}

func TestARemovedEpisodeComesBackOnlyWhenAsked(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2026-03-01", "2026-03-02", "2026-03-20"})
	app := f.anonymous()
	f.signIn(adminName).request(`{"mediaType":"tv","mediaId":700}`)
	f.next()
	f.arrives(1, 1, 2)
	f.want("complete", Available, "", "")
	f.removed(1, 2)
	f.want("removed", Available, "", "1x2")
	f.tomorrow()
	f.refresh()
	f.want("the daily check leaves it", Available, "", "1x2")

	f.now = f.now.AddDate(0, 0, 10)
	r := f.want("a new episode does not bring it back", Pending, "1x3", "1x2")
	if !r.Had[Episode{1, 2}] {
		t.Error("the search may copy the removed episode")
	}
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/again", r.ID), "", nil)
	if r = f.next(); codes(r.Missing) != "1x2 1x3" || !slices.Equal(r.Asked, []int{1}) || codes(r.Back) != "1x2" || r.Had[Episode{1, 2}] {
		t.Errorf("get again searched for %q, asked %v, back %q", codes(r.Missing), r.Asked, codes(r.Back))
	}
	app.do(http.StatusNotFound, http.MethodPost, "/panel/requests/99/again", "", nil)

	// Requesting the series again in a player asks for it too.
	f.arrives(1, 2, 3)
	f.want("complete again", Available, "", "")
	f.removed(1, 1)
	f.want("another is removed", Available, "", "1x1")
	f.signIn(adminName).request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`)
	if r = f.next(); codes(r.Missing) != "1x1" {
		t.Errorf("requesting again searched for %q", codes(r.Missing))
	}
}

func TestSeasonsThatComeOutLater(t *testing.T) {
	for _, future := range []bool{true, false} {
		f := newFollowRig(t)
		app := f.anonymous()
		f.lists([]string{"2025-01-01"}, []string{"2026-01-01"})
		app.do(http.StatusCreated, http.MethodPost, "/panel/requests", fmt.Sprintf(`{"mediaType":"tv","tmdbId":700,"seasons":[2],"future":%t}`, future), nil)
		f.next()
		f.arrives(2, 1)
		if r := f.want("season 2 is there", Available, "", ""); !slices.Equal(r.NewSeasons, []int{1}) || r.Future != future {
			t.Errorf("new seasons %v, future %v", r.NewSeasons, r.Future)
		}
		f.lists([]string{"2025-01-01"}, []string{"2026-01-01"}, []string{"2026-03-12", "2026-03-19"})
		f.tomorrow()
		f.refresh()
		r := f.want("season 3 is announced", Available, "", "")
		if !future {
			if !slices.Equal(r.NewSeasons, []int{1, 3}) {
				t.Errorf("new seasons %v", r.NewSeasons)
			}
			app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/future", r.ID), `{"future":true}`, nil)
			app.do(http.StatusBadRequest, http.MethodPost, fmt.Sprintf("/panel/requests/%d/future", r.ID), `{}`, nil)
			f.refresh()
		}
		f.tomorrow()
		f.refresh()
		f.want("season 3 started", Pending, "3x1", "")
	}
}

func TestSeasonsThatWereOutAreNotFutureOnes(t *testing.T) {
	f := newFollowRig(t)
	app := f.anonymous()
	f.lists([]string{"2024-01-01"}, []string{"2025-01-01"}, []string{"2026-01-01"})
	id := func() int64 { return f.only().ID }
	app.do(http.StatusCreated, http.MethodPost, "/panel/requests", `{"mediaType":"tv","tmdbId":700,"seasons":[1],"future":true}`, nil)
	f.next()
	f.arrives(1, 1)
	f.tomorrow()
	f.refresh()
	if r := f.want("only season 1 was picked", Available, "", ""); len(r.Seasons) != 1 || !slices.Equal(r.NewSeasons, []int{2, 3}) {
		t.Errorf("seasons %v, new seasons %v", r.Seasons, r.NewSeasons)
	}
	// Turning it off and on again counts from then. Asking for it twice does not.
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/future", id()), `{"future":false}`, nil)
	f.lists([]string{"2024-01-01"}, []string{"2025-01-01"}, []string{"2026-01-01"}, []string{f.now.Format(time.DateOnly)})
	f.tomorrow()
	f.refresh()
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/future", id()), `{"future":true}`, nil)
	f.refresh()
	f.want("season 4 came out while it was off", Available, "", "")
	f.lists([]string{"2024-01-01"}, []string{"2025-01-01"}, []string{"2026-01-01"}, []string{"2026-01-02"},
		[]string{f.now.AddDate(0, 0, 1).Format(time.DateOnly)})
	f.tomorrow()
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/future", id()), `{"future":true}`, nil)
	f.refresh()
	f.want("season 5", Pending, "5x1", "")
}

func TestASeasonThatDidNotAirWaits(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2026-03-12"})
	f.signIn(adminName).request(`{"mediaType":"tv","mediaId":700}`)
	f.refresh()
	if r := f.want("not aired", Pending, "", ""); r.Message != notAired {
		t.Errorf("message = %q", r.Message)
	}
	f.now = f.now.AddDate(0, 0, 2)
	f.want("aired", Pending, "1x1", "")
	if len(f.searched) != 0 {
		t.Error("searched before it aired")
	}
}

func TestWhatAGuestAddsToAFollowedSeriesWaits(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2025-01-01"}, []string{"2026-01-01"})
	app, admin, guest := f.anonymous(), f.signIn(adminName), f.signIn(memberName)
	app.do(http.StatusOK, http.MethodPost, "/panel/requests/approval", `{"required":true}`, nil)
	id := admin.request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`).ID
	f.next()
	f.arrives(1, 1)
	f.want("season 1", Available, "", "")
	decide := func(verb string) {
		t.Helper()
		app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/%s", id, verb), "", nil)
	}

	guest.request(`{"mediaType":"tv","mediaId":700,"seasons":"all"}`)
	if r := f.only(); r.Status != Waiting {
		t.Errorf("a guest's season is %s", r.Status)
	}
	// Declining takes back the season and the wish for later ones, not the request of the administrator.
	decide("decline")
	if r := f.want("declined", Available, "", ""); len(r.Seasons) != 1 || r.Future {
		t.Errorf("after declining: %+v", r)
	}
	f.removed(1, 1)
	f.want("removed", Available, "", "1x1")
	guest.request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`)
	if r := f.only(); r.Status != Waiting {
		t.Errorf("a removed file a guest asks for is %s", r.Status)
	}
	decide("decline")
	f.want("declined again", Available, "", "1x1")
	guest.request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`)
	if len(f.searched) != 0 {
		t.Fatal("searched before anybody approved")
	}
	decide("approve")
	if r := f.next(); codes(r.Missing) != "1x1" {
		t.Errorf("approved: searched for %q", codes(r.Missing))
	}
}

func TestALaterSeasonOfAGuestWaits(t *testing.T) {
	f := newFollowRig(t)
	f.lists([]string{"2025-01-01"})
	app := f.anonymous()
	app.do(http.StatusOK, http.MethodPost, "/panel/requests/approval", `{"required":true}`, nil)
	id := f.signIn(memberName).request(`{"mediaType":"tv","mediaId":700}`).ID
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/approve", id), "", nil)
	f.next()
	f.arrives(1, 1)
	f.want("season 1", Available, "", "")

	f.lists([]string{"2025-01-01"}, []string{"2026-03-10"})
	f.tomorrow()
	f.refresh()
	f.want("season 2 comes out", Waiting, "2x1", "")
	app.do(http.StatusOK, http.MethodPost, fmt.Sprintf("/panel/requests/%d/decline", id), "", nil)
	f.tomorrow()
	f.refresh()
	if r := f.want("a declined season stays away", Available, "", ""); !slices.Equal(r.NewSeasons, []int{2}) {
		t.Errorf("new seasons %v", r.NewSeasons)
	}
}

func TestARequestFromBeforeFollowing(t *testing.T) {
	f := newFollowRig(t)
	f.arrives(1, 1, 3)
	// Older versions stored only the count of the day, and had none of the tables that follow a series.
	if _, err := f.accounts.DB().Exec(`DROP TABLE request_follows; DROP TABLE request_episodes;
		INSERT INTO requests(media_type, tmdb_id, title, seasons_json, status, created_at, updated_at)
		VALUES('tv', 700, 'New Show', '[{"number":1,"episodes":3}]', 'available', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	service, err := New(t.Context(), f.service.o)
	if err != nil {
		t.Fatal(err)
	}
	service.store.now = f.service.store.now
	f.service = service
	f.lists([]string{"2026-03-01", "2026-03-02", "2026-03-03", "2026-03-09"}, []string{"2026-03-09"})
	f.refresh()
	r := f.want("the first check", Pending, "1x4", "1x2")
	if r.Future || !slices.Equal(r.NewSeasons, []int{2}) {
		t.Errorf("future %v, new seasons %v", r.Future, r.NewSeasons)
	}
}

func TestARemovedFilmIsGone(t *testing.T) {
	r := newRig(t, true)
	r.signIn(adminName).request(`{"mediaType":"movie","mediaId":603}`)
	if err := r.cat.Delete(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	all, err := r.service.Requests(t.Context())
	if err != nil || len(all) != 1 || !all[0].Gone {
		t.Fatalf("%+v, %v", all, err)
	}
	if again, err := r.service.Again(t.Context(), all[0].ID, ""); err != nil || again.Status != Pending {
		t.Errorf("get again = %+v, %v", again, err)
	}
}

func TestACheckThatFailsDoesNotHoldUpTheOthers(t *testing.T) {
	f := newFollowRig(t)
	app := f.signIn(adminName)
	app.request(`{"mediaType":"tv","mediaId":700}`)
	app.request(`{"mediaType":"tv","mediaId":500}`)
	f.next()
	f.next()
	f.tomorrow()
	f.tmdb.setDown(true)
	for range 2 {
		if err := f.service.Refresh(t.Context()); err == nil {
			t.Fatal("the failure is not reported")
		}
	}
	if err := f.service.Refresh(t.Context()); err != nil {
		t.Errorf("tried again at once: %v", err)
	}
}

func TestMissingEpisodesOfASeason(t *testing.T) {
	had := func(numbers ...int) map[Episode]bool {
		out := map[Episode]bool{}
		for _, n := range numbers {
			out[Episode{2, n}] = true
		}
		return out
	}
	list := func(first int, dates ...string) listedSeason {
		l := listedSeason{Number: 2, Count: len(dates)}
		for i, date := range dates {
			l.Episodes = append(l.Episodes, listedEpisode{first + i, date})
		}
		return l
	}
	started := list(1, "", "")
	started.Date = "2020-01-01"
	for name, c := range map[string]struct {
		season listedSeason
		had    map[Episode]bool
		want   string
	}{
		"unaired is left out":                     {list(1, "2026-03-10", "2026-03-11"), had(), "[1]"},
		"no date before one that aired":           {list(1, "", "2026-03-01", ""), had(), "[1 2]"},
		"no dates in a season that started":       {started, had(1), "[2]"},
		"no dates at all":                         {list(1, "", ""), had(), "[]"},
		"early episode does not hide a gap":       {list(1, "2026-03-01", "2026-03-02", "2026-03-20"), had(1, 3), "[2]"},
		"numbered on from the season before":      {list(13, "2026-01-01", "2026-01-02"), had(1, 2), "[]"},
		"numbered on, and one is not there":       {list(13, "2026-01-01", "2026-01-02"), had(1), "[13 14]"},
		"episodes of another season do not count": {list(1, "2026-01-01"), map[Episode]bool{{1, 1}: true}, "[1]"},
	} {
		got := []int{}
		for _, e := range c.season.missing(c.had, followDay) {
			got = append(got, e.Number)
		}
		if fmt.Sprint(got) != c.want {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}

func TestPanelSeasons(t *testing.T) {
	r := newRig(t, true)
	app := r.anonymous()
	app.do(http.StatusCreated, http.MethodPost, "/panel/requests", `{"mediaType":"tv","tmdbId":500,"seasons":[1]}`, nil)
	var got struct {
		Items             []seasonView
		Requested, Future bool
	}
	app.get("/panel/shows/500/seasons", &got)
	want := []seasonView{{1, 2, 2, true}, {2, 2, 1, false}, {3, 8, 0, false}}
	if !slices.Equal(got.Items, want) || !got.Requested || got.Future {
		t.Errorf("seasons = %+v", got)
	}
	app.do(http.StatusNotFound, http.MethodGet, "/panel/shows/1/seasons", "", nil)
}

func TestSeasonsOfTheLibraryThatWaitAreStillFollowed(t *testing.T) {
	for name, first := range map[string]string{"asked by a guest alone": "", "added by a guest": adminName} {
		f := newFollowRig(t)
		f.lists([]string{"2025-01-01"}, []string{"2025-02-01"})
		f.arrives(1, 1)
		f.arrives(2, 1)
		f.anonymous().do(http.StatusOK, http.MethodPost, "/panel/requests/approval", `{"required":true}`, nil)
		if first != "" {
			f.signIn(first).request(`{"mediaType":"tv","mediaId":700,"seasons":[1]}`)
		}
		f.signIn(memberName).request(`{"mediaType":"tv","mediaId":700,"seasons":[1,2]}`)
		f.refresh()
		f.want(name, Available, "", "")
		f.lists([]string{"2025-01-01", "2026-03-11"}, []string{"2025-02-01"})
		f.tomorrow()
		f.refresh()
		f.want(name+", a day later", Waiting, "1x2", "")
	}
}
