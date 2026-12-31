package jfapi

import "context"

// titleKey names a film or series by its TMDB id.
type titleKey struct {
	series bool
	tmdb   int
}

// titles returns the films or series of the library with this TMDB id.
func (s *Server) titles(snap *snapshot, key titleKey) []*node {
	kind := kindMovie
	if key.series {
		kind = kindSeries
	}
	var out []*node
	for _, view := range snap.views {
		for _, title := range view.Children {
			if title.Kind == kind && s.details.tmdbID(title) == key.tmdb {
				out = append(out, title)
			}
		}
	}
	return out
}

func nodeIDs(nodes []*node) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}

// Favorite reports whether this user marked the film or series, which the library need not have.
func (s *Server) Favorite(ctx context.Context, userID string, series bool, tmdb int) (bool, error) {
	key := titleKey{series, tmdb}
	plays, err := s.playStates(ctx, userID)
	if err != nil {
		return false, err
	}
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return false, err
	}
	for _, n := range s.titles(snap, key) {
		if plays[n.ID].Favorite {
			return true, nil
		}
	}
	waiting, err := s.store.waitingFavorites(ctx, userID)
	if err != nil {
		return false, err
	}
	return waiting[key], nil
}

// SetFavorite marks or unmarks a film or series for a user. A title the library does not have yet is
// kept aside, and marked once its files arrive.
func (s *Server) SetFavorite(ctx context.Context, userID string, series bool, tmdb int, favorite bool) error {
	key := titleKey{series, tmdb}
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return err
	}
	ids := nodeIDs(s.titles(snap, key))
	if err := s.store.UpdatePlayState(ctx, userID, ids, func(p *PlayState) { p.Favorite = favorite }); err != nil {
		return err
	}
	if favorite && len(ids) == 0 {
		return s.store.addWaitingFavorite(ctx, userID, key)
	}
	return s.store.removeWaitingFavorite(ctx, userID, key)
}

// settleFavorites marks the waiting titles that arrived. From then on they are marks like any
// other, so an app can take them away.
func (s *Server) settleFavorites(ctx context.Context, userID string) error {
	waiting, err := s.store.waitingFavorites(ctx, userID)
	if err != nil || len(waiting) == 0 {
		return err
	}
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return err
	}
	for key := range waiting {
		if len(s.titles(snap, key)) == 0 {
			continue
		}
		if err := s.SetFavorite(ctx, userID, key.series, key.tmdb, true); err != nil {
			return err
		}
	}
	return nil
}

// playStates is what a user played or marked, with the favorites that arrived since.
func (s *Server) playStates(ctx context.Context, userID string) (map[string]PlayState, error) {
	if err := s.settleFavorites(ctx, userID); err != nil {
		return nil, err
	}
	return s.store.PlayStates(ctx, userID)
}

// waitingFavorites lists what a user marked before the library had it.
func (s *Store) waitingFavorites(ctx context.Context, userID string) (map[titleKey]bool, error) {
	return s.queryWaiting(ctx, `SELECT series, tmdb FROM waiting_favorites WHERE user_id=?`, userID)
}

// allWaitingFavorites lists what any user marked before the library had it.
func (s *Store) allWaitingFavorites(ctx context.Context) (map[titleKey]bool, error) {
	return s.queryWaiting(ctx, `SELECT series, tmdb FROM waiting_favorites`)
}

func (s *Store) queryWaiting(ctx context.Context, query string, args ...any) (map[titleKey]bool, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[titleKey]bool{}
	for rows.Next() {
		var key titleKey
		if err := rows.Scan(&key.series, &key.tmdb); err != nil {
			return nil, err
		}
		out[key] = true
	}
	return out, rows.Err()
}

func (s *Store) addWaitingFavorite(ctx context.Context, userID string, key titleKey) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO waiting_favorites(user_id, series, tmdb) VALUES(?,?,?)`,
		userID, key.series, key.tmdb)
	return err
}

func (s *Store) removeWaitingFavorite(ctx context.Context, userID string, key titleKey) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM waiting_favorites WHERE user_id=? AND series=? AND tmdb=?`,
		userID, key.series, key.tmdb)
	return err
}
