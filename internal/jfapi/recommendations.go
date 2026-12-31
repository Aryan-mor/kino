package jfapi

import (
	"cmp"
	"math/rand/v2"
	"net/http"
	"slices"

	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	defaultCategories    = 5
	defaultCategoryItems = 8
	// How many films rows can start from. Each one is compared with the whole library.
	maxPlayedBaselines = 7
	maxLikedBaselines  = 10
	// How many directors, and how many lead actors, of each watched film rows can start from.
	maxPeoplePerFilm = 3
)

// Reasons for a row, as Jellyfin names them.
const (
	similarToPlayed = "SimilarToRecentlyPlayed"
	similarToLiked  = "SimilarToLikedItem"
	sameDirector    = "HasDirectorFromRecentlyPlayed"
	sameActor       = "HasActorFromRecentlyPlayed"
)

// recommendation is Jellyfin's RecommendationDto: films for one reason.
type recommendation struct {
	Items        []itemDTO `json:"Items"`
	Type         string    `json:"RecommendationType"`
	BaselineName string    `json:"BaselineItemName"`
	CategoryID   string    `json:"CategoryId"`
}

// baseline is a film or a person a row starts from.
type baseline struct {
	reason, id, name string
	key              string         // the same for two copies of one film
	films            func() []*node // best first
}

// handleRecommendations lists films like the ones the viewer watched last or marked, and films by the
// people of the watched ones. It leaves out watched films, and shows no film twice.
func (s *Server) handleRecommendations(w http.ResponseWriter, r *http.Request) {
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
	q["recursive"], q["includeitemtypes"] = []string{"true"}, []string{kindMovie}
	films := s.filter(q, candidates(q, snap, nil), plays)

	hidden, used := map[string]bool{}, map[string]bool{}
	for _, n := range films {
		if plays[n.ID].Played {
			hidden[s.titleKey(n)] = true
		}
	}
	categories, perRow := q.number("categorylimit", defaultCategories), q.number("itemlimit", defaultCategoryItems)
	rows := []recommendation{}
	for _, b := range s.baselines(films, plays) {
		if len(rows) >= categories {
			break
		}
		if used[b.key] {
			continue
		}
		var nodes []*node
		for _, n := range b.films() {
			if key := s.titleKey(n); !hidden[key] && len(nodes) < perRow {
				hidden[key] = true
				nodes = append(nodes, n)
			}
		}
		if len(nodes) == 0 {
			continue
		}
		used[b.key] = true
		items, err := s.listed(r, nodes)
		if err != nil {
			s.fail(w, err)
			return
		}
		rows = append(rows, recommendation{Items: items, Type: b.reason, BaselineName: b.name, CategoryID: b.id})
	}
	writeJSON(w, rows)
}

// titleKey is the same for two copies of one film.
func (s *Server) titleKey(n *node) string {
	if id := s.details.tmdbID(n); id > 0 {
		return itoa(id)
	}
	return n.ID
}

// baselines takes the films watched last, the marked ones, and the directors and actors of the watched
// ones in turn. Marked films have no date, so they come in random order, or the same few would always
// be used.
func (s *Server) baselines(films []*node, plays map[string]PlayState) []baseline {
	var played, liked []*node
	for _, n := range films {
		if plays[n.ID].Played {
			played = append(played, n)
		}
		if plays[n.ID].Favorite {
			liked = append(liked, n)
		}
	}
	slices.SortStableFunc(played, func(a, b *node) int { return plays[b.ID].LastPlayed.Compare(plays[a.ID].LastPlayed) })
	rand.Shuffle(len(liked), func(i, j int) { liked[i], liked[j] = liked[j], liked[i] })
	played, liked = played[:min(maxPlayedBaselines, len(played))], liked[:min(maxLikedBaselines, len(liked))]

	kinds := [][]baseline{
		s.filmBaselines(played, similarToPlayed), s.filmBaselines(liked, similarToLiked),
		s.peopleBaselines(played, films, tmdb.JobDirector, sameDirector), s.peopleBaselines(played, films, tmdb.JobActor, sameActor),
	}
	longest := 0
	for _, kind := range kinds {
		longest = max(longest, len(kind))
	}
	var out []baseline
	for i := range longest {
		for _, kind := range kinds {
			if i < len(kind) {
				out = append(out, kind[i])
			}
		}
	}
	return out
}

func (s *Server) filmBaselines(films []*node, reason string) []baseline {
	var out []baseline
	for _, n := range films {
		out = append(out, baseline{reason, n.ID, s.facts(n).name, s.titleKey(n), func() []*node { return s.similar(n) }})
	}
	return out
}

// peopleBaselines are the people who did this job in the watched films.
func (s *Server) peopleBaselines(watched, films []*node, job, reason string) []baseline {
	var out []baseline
	for _, n := range watched {
		found := 0
		for _, c := range s.credits(n) {
			if c.Job != job || found == maxPeoplePerFilm {
				continue
			}
			found++
			id := s.facetID(facetPerson, itoa(c.ID))
			out = append(out, baseline{reason, id, c.Name, id, func() []*node { return s.filmsWith(c.ID, job, films) }})
		}
	}
	return out
}

// filmsWith returns the films this person did this job in, the best rated first.
func (s *Server) filmsWith(person int, job string, films []*node) []*node {
	var out []*node
	for _, n := range films {
		if slices.ContainsFunc(s.credits(n), func(c tmdb.Credit) bool { return c.ID == person && c.Job == job }) {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, func(a, b *node) int { return cmp.Compare(s.facts(b).rating, s.facts(a).rating) })
	return out
}
