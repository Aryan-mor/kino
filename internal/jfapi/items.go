package jfapi

import (
	"cmp"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	defaultLatest = 20
	defaultNextUp = 50
)

// page cuts a list the way startIndex and limit ask. A limit of zero means no items, only the count.
func page[T any](q query, all []T) (part []T, start int) {
	start = min(q.number("startindex", 0), len(all))
	end := len(all)
	if limit := q.number("limit", -1); limit >= 0 {
		end = min(start+limit, end)
	}
	return all[start:end], start
}

// writePage answers with one page of nodes.
func (s *Server) writePage(w http.ResponseWriter, r *http.Request, nodes []*node) {
	part, start := page(queryOf(r), nodes)
	items, err := s.listed(r, part)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, queryResult[itemDTO]{Items: items, TotalRecordCount: len(nodes), StartIndex: start})
}

// listed draws nodes for the viewer, with their people and files when the request asks for them.
func (s *Server) listed(r *http.Request, nodes []*node) ([]itemDTO, error) {
	items, err := s.items(r.Context(), viewer(r), nodes)
	if err != nil {
		return nil, err
	}
	fields := queryOf(r).set("fields")
	if fields["people"] {
		for i, n := range nodes {
			items[i].People = s.people(n)
		}
	}
	if fields["mediasources"] || fields["mediastreams"] {
		err = s.addSources(r, items, nodes)
	}
	return items, err
}

// addSources lists the files of each item. The subtitles beside them are left out of lists, because
// finding those can take a read from Telegram.
func (s *Server) addSources(r *http.Request, items []itemDTO, nodes []*node) error {
	for i, n := range nodes {
		if n.folder() || n.Kind == kindPhoto {
			continue
		}
		sources, err := s.sources(r.Context(), n, false, sessionOf(r).Token)
		if err != nil {
			return err
		}
		items[i].MediaSources, items[i].MediaStreams = sources, sources[0].MediaStreams
	}
	return nil
}

func (s *Server) handleViews(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	own, err := s.ownViews(r, snap)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writePage(w, r, shownViews(snap, own))
}

// shownViews leaves the home library and the own views out until something is in them.
func shownViews(snap *snapshot, own []*node) []*node {
	return slices.DeleteFunc(slices.Concat(snap.views, own), func(v *node) bool {
		return (v.Key == "view:home" || slices.Contains(own, v)) && len(v.Children) == 0
	})
}

func (s *Server) handleItems(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	plays, err := s.playStates(r.Context(), viewer(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	own, err := s.ownViews(r, snap)
	if err != nil {
		s.fail(w, err)
		return
	}
	q := queryOf(r)
	nodes := s.filter(q, candidates(q, snap, own), plays)
	s.sort(q, nodes, plays)
	s.writePage(w, r, s.withFacets(q, snap, nodes))
}

// candidates are the items a query looks at, before its filters. own comes from ownViews, and is nil
// when the query cannot reach those.
func candidates(q query, snap *snapshot, own []*node) []*node {
	find := func(id string) *node {
		if n := snap.byID[id]; n != nil {
			return n
		}
		return ownItem(own, id)
	}
	if ids := q.list("ids"); len(ids) > 0 {
		var out []*node
		for _, id := range ids {
			if n := find(normalID(id)); n != nil {
				out = append(out, n)
			}
		}
		return out
	}
	recursive, _ := q.flag("recursive")
	recursive = recursive || q.get("searchterm") != ""
	parent := normalID(firstOf(q.get("parentid"), q.get("seasonid"), q.get("seriesid")))
	if parent == "" {
		if recursive {
			nodes := snap.all()
			for _, view := range own {
				nodes = append(nodes, view.Children...)
			}
			return nodes
		}
		return shownViews(snap, own)
	}
	n := find(parent)
	if n == nil {
		return nil
	}
	if recursive && !slices.Contains(own, n) {
		return n.below()
	}
	return slices.Clone(n.Children)
}

// filter keeps the items that fit every condition of the query.
func (s *Server) filter(q query, nodes []*node, plays map[string]PlayState) []*node {
	include, exclude := q.set("includeitemtypes"), q.set("excludeitemtypes")
	media, years, genres := q.set("mediatypes"), q.set("years"), genreSet(q)
	search := strings.ToLower(strings.TrimSpace(q.get("searchterm")))
	prefix := strings.ToLower(q.get("namestartswith"))
	conditions := stateConditions(q)

	keep := func(n *node) bool {
		kind := strings.ToLower(n.Kind)
		if len(include) > 0 && !include[kind] || exclude[kind] {
			return false
		}
		if len(media) > 0 && !media[strings.ToLower(mediaType(n))] {
			return false
		}
		if len(years) > 0 || len(genres) > 0 || search != "" || prefix != "" {
			f := s.facts(n)
			if len(years) > 0 && !years[itoa(cmp.Or(tmdb.Year(f.date), n.Year))] {
				return false
			}
			if len(genres) > 0 && !slices.ContainsFunc(f.genres, func(g string) bool { return genres[strings.ToLower(g)] }) {
				return false
			}
			if search != "" && !matchesSearch(search, f.name, f.original, n.Name) {
				return false
			}
			if prefix != "" && !strings.HasPrefix(s.sortName(n), prefix) {
				return false
			}
		}
		if len(conditions) == 0 {
			return true
		}
		data := s.userDataOf(n, plays)
		for _, fits := range conditions {
			if !fits(n, data) {
				return false
			}
		}
		return true
	}
	return slices.DeleteFunc(nodes, func(n *node) bool { return !keep(n) })
}

// genreSet reads genres, which may hold commas in no name TMDB has, so both separators work.
func genreSet(q query) map[string]bool {
	out := map[string]bool{}
	for _, v := range q["genres"] {
		for _, g := range strings.FieldsFunc(v, func(r rune) bool { return r == '|' || r == ',' }) {
			out[strings.ToLower(strings.TrimSpace(g))] = true
		}
	}
	return out
}

func matchesSearch(term string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return strings.Contains(strings.ToLower(name), term) })
}

type condition func(n *node, data userData) bool

// stateConditions reads what the query asks about the viewer's own state.
func stateConditions(q query) []condition {
	played := func(want bool) condition {
		return func(_ *node, d userData) bool { return d.Played == want }
	}
	favorite := func(want bool) condition {
		return func(_ *node, d userData) bool { return d.IsFavorite == want }
	}
	folder := func(want bool) condition {
		return func(n *node, _ userData) bool { return n.folder() == want }
	}
	named := map[string]condition{
		"isplayed": played(true), "isunplayed": played(false),
		"isfavorite": favorite(true), "isfavoriteorlikes": favorite(true),
		"isfolder": folder(true), "isnotfolder": folder(false),
		"isresumable": func(_ *node, d userData) bool { return d.PlaybackPositionTicks > 0 },
	}
	var out []condition
	for name := range q.set("filters") {
		if c := named[name]; c != nil {
			out = append(out, c)
		}
	}
	if want, given := q.flag("isplayed"); given {
		out = append(out, played(want))
	}
	if want, given := q.flag("isfavorite"); given {
		out = append(out, favorite(want))
	}
	return out
}

// sort orders the items by the query. Without an order they stay as the library lists them.
func (s *Server) sort(q query, nodes []*node, plays map[string]PlayState) {
	keys := q.list("sortby")
	if len(keys) == 0 {
		return
	}
	orders := q.list("sortorder")
	var compare []func(a, b *node) int
	for i, key := range keys {
		if strings.EqualFold(key, "Random") {
			rand.Shuffle(len(nodes), func(i, j int) { nodes[i], nodes[j] = nodes[j], nodes[i] })
			return
		}
		by := s.comparer(strings.ToLower(key), plays)
		if by == nil {
			continue
		}
		if len(orders) > 0 && strings.HasPrefix(strings.ToLower(orders[min(i, len(orders)-1)]), "desc") {
			ascending := by
			by = func(a, b *node) int { return ascending(b, a) }
		}
		compare = append(compare, by)
	}
	slices.SortStableFunc(nodes, func(a, b *node) int {
		for _, by := range compare {
			if c := by(a, b); c != 0 {
				return c
			}
		}
		return 0
	})
}

func (s *Server) comparer(key string, plays map[string]PlayState) func(a, b *node) int {
	switch key {
	case "sortname", "name":
		return comparing(s.sortName)
	case "seriessortname":
		return comparing(func(n *node) string {
			if series := n.series(); series != nil {
				return s.sortName(series)
			}
			return s.sortName(n)
		})
	case "datecreated", "datelastcontentadded", "datelastmediaadded":
		return comparing(func(n *node) int64 { return n.Added.Unix() })
	case "premieredate":
		return comparing(func(n *node) string { return firstOf(s.facts(n).date, itoa(n.Year)) })
	case "productionyear":
		return comparing(func(n *node) int { return cmp.Or(tmdb.Year(s.facts(n).date), n.Year) })
	case "communityrating":
		return comparing(func(n *node) float64 { return s.facts(n).rating })
	case "runtime":
		return comparing(s.runtimeTicks)
	case "dateplayed", "seriesdateplayed":
		return comparing(func(n *node) int64 { return lastPlayed(n, plays).Unix() })
	case "playcount":
		return comparing(func(n *node) int { return plays[n.ID].PlayCount })
	case "indexnumber":
		return comparing(func(n *node) int { return n.Number })
	case "parentindexnumber":
		return comparing(seasonOrder)
	}
	return nil
}

func comparing[T cmp.Ordered](value func(*node) T) func(a, b *node) int {
	return func(a, b *node) int { return cmp.Compare(value(a), value(b)) }
}

// lastPlayed is when anything in n was last played.
func lastPlayed(n *node, plays map[string]PlayState) time.Time {
	at := plays[n.ID].LastPlayed
	for _, leaf := range n.leaves() {
		at = later(at, plays[leaf.ID].LastPlayed)
	}
	return at
}

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request) {
	if f := s.facetAt(r); f != nil {
		writeJSON(w, s.facetItem(f))
		return
	}
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	// Someone is looking at this title now, so its details are read ahead of the background pass.
	if err := s.details.ensure(r.Context(), detailsOwner(n)); err != nil {
		s.log.Debug("cannot read title details", "err", err)
	}
	items, err := s.items(r.Context(), viewer(r), []*node{n})
	if err != nil {
		s.fail(w, err)
		return
	}
	items[0].People = s.people(n)
	if !n.folder() && n.Kind != kindPhoto {
		sources, err := s.sources(r.Context(), n, true, sessionOf(r).Token)
		if err != nil {
			s.fail(w, err)
			return
		}
		items[0].MediaSources, items[0].MediaStreams = sources, sources[0].MediaStreams
	}
	writeJSON(w, items[0])
}

// detailsOwner is the item whose lookup describes n. An episode is part of its season.
func detailsOwner(n *node) *node {
	if n.Kind == kindEpisode {
		return n.Parent
	}
	return n
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	plays, err := s.playStates(r.Context(), viewer(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := queryOf(r)
	nodes := snap.all()
	if parent := normalID(q.get("parentid")); parent != "" {
		nodes = nil
		if n := snap.byID[parent]; n != nil {
			nodes = n.below()
		}
	}
	nodes = slices.DeleteFunc(s.filter(q, nodes, plays), func(n *node) bool {
		return n.folder() || plays[n.ID].PositionTicks <= 0
	})
	slices.SortStableFunc(nodes, func(a, b *node) int { return plays[b.ID].LastPlayed.Compare(plays[a.ID].LastPlayed) })
	s.writePage(w, r, nodes)
}

// handleLatest lists what was added last. New episodes are shown as their series.
func (s *Server) handleLatest(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	userID := viewer(r)
	plays, err := s.playStates(r.Context(), userID)
	if err != nil {
		s.fail(w, err)
		return
	}
	q := queryOf(r)
	views := snap.views
	if parent := normalID(q.get("parentid")); parent != "" {
		views = nil
		if n := snap.byID[parent]; n != nil {
			views = []*node{n}
		}
	}
	group, given := q.flag("groupitems")
	group = group || !given
	var nodes []*node
	for _, v := range views {
		if group {
			nodes = append(nodes, v.Children...)
		} else {
			nodes = append(nodes, v.leaves()...)
		}
	}
	// A grouped answer holds series where the client asked for episodes.
	if group && q.set("includeitemtypes")["episode"] {
		q["includeitemtypes"] = append(q["includeitemtypes"], kindSeries)
	}
	nodes = s.filter(q, nodes, plays)
	slices.SortStableFunc(nodes, func(a, b *node) int { return b.Added.Compare(a.Added) })
	nodes = nodes[:min(q.number("limit", defaultLatest), len(nodes))]
	items, err := s.items(r.Context(), userID, nodes)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, items)
}

func (s *Server) handleSeasons(w http.ResponseWriter, r *http.Request) {
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	s.writePage(w, r, n.Children)
}

func (s *Server) handleEpisodes(w http.ResponseWriter, r *http.Request) {
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	q := queryOf(r)
	season, start := normalID(q.get("seasonid")), normalID(q.get("startitemid"))
	number := q.number("season", -1)
	var episodes []*node
	for _, e := range n.leaves() {
		if season != "" && e.Parent.ID != season || season == "" && number >= 0 && e.Season != number {
			continue
		}
		episodes = append(episodes, e)
	}
	if i := slices.IndexFunc(episodes, func(e *node) bool { return e.ID == start }); i > 0 {
		episodes = episodes[i:]
	}
	s.writePage(w, r, episodes)
}

func (s *Server) handleNextUp(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	plays, err := s.playStates(r.Context(), viewer(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := queryOf(r)
	only := normalID(q.get("seriesid"))
	type next struct {
		episode *node
		at      time.Time
	}
	var list []next
	for _, n := range snap.all() {
		if n.Kind != kindSeries || only != "" && n.ID != only {
			continue
		}
		at := lastPlayed(n, plays)
		if at.IsZero() && only == "" {
			continue
		}
		if e := nextEpisode(n, plays); e != nil {
			list = append(list, next{e, at})
		}
	}
	slices.SortStableFunc(list, func(a, b next) int { return b.at.Compare(a.at) })
	nodes := make([]*node, 0, len(list))
	for _, e := range list {
		nodes = append(nodes, e.episode)
	}
	if q.get("limit") == "" {
		nodes = nodes[:min(defaultNextUp, len(nodes))]
	}
	s.writePage(w, r, nodes)
}

// nextEpisode is the one to watch after the episode played last: that one itself when it was left
// in the middle, or else the first unwatched one after it. Specials are never suggested.
func nextEpisode(series *node, plays map[string]PlayState) *node {
	episodes := slices.DeleteFunc(series.leaves(), func(e *node) bool { return e.Season == 0 })
	last := -1
	for i, e := range episodes {
		at := plays[e.ID].LastPlayed
		if !at.IsZero() && (last < 0 || !at.Before(plays[episodes[last].ID].LastPlayed)) {
			last = i
		}
	}
	if last >= 0 && plays[episodes[last].ID].PositionTicks > 0 {
		return episodes[last]
	}
	for _, e := range episodes[last+1:] {
		if !plays[e.ID].Played {
			return e
		}
	}
	return nil
}
