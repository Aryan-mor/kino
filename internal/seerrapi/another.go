package seerrapi

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Aryan-mor/kino/internal/jfapi"
)

// anotherSchema holds the films another file is looked for, with the files each had then.
const anotherSchema = `
CREATE TABLE IF NOT EXISTS request_another (request_id INTEGER PRIMARY KEY, had_json TEXT NOT NULL);
`

// Another looks for one more file of a film that is in the library, for when the one there is bad.
// The search goes on until such a file is in the library. Nothing is removed.
func (s *Service) Another(ctx context.Context, tmdb int, userID string) (Request, error) {
	return s.Create(ctx, NewRequest{Type: Movie, TMDB: tmdb, Again: true, Another: true, UserID: userID, Admin: true})
}

// settleAnother finishes a request once the film has a file it did not have when another one was
// asked for.
func (s *Service) settleAnother(ctx context.Context, r *Request, t *jfapi.Title) error {
	if t == nil || !slices.ContainsFunc(t.Files, func(f jfapi.TitleFile) bool { return !sameAsOne(f, r.Another) }) {
		return nil
	}
	if _, err := s.store.db.ExecContext(ctx, `DELETE FROM request_another WHERE request_id=?`, r.ID); err != nil {
		return err
	}
	r.Another = nil
	return s.finish(ctx, r)
}

// sameAsOne reports a file that is one of these, by its document or by its name and size.
func sameAsOne(f jfapi.TitleFile, had []jfapi.TitleFile) bool {
	return slices.ContainsFunc(had, func(h jfapi.TitleFile) bool {
		return f.Doc == h.Doc || (f.Name != "" && f.Name == h.Name && f.Size == h.Size)
	})
}

func lookForAnother(ctx context.Context, db execer, id int64, had []jfapi.TitleFile) error {
	raw, err := json.Marshal(had)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO request_another(request_id, had_json) VALUES(?,?)
		ON CONFLICT(request_id) DO UPDATE SET had_json=excluded.had_json`, id, string(raw))
	return err
}
