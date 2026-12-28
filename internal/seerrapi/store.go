package seerrapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Aryan-mor/kino/internal/jfapi"
)

const schema = `
CREATE TABLE IF NOT EXISTS requests (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	media_type     TEXT NOT NULL CHECK (media_type IN ('movie', 'tv')),
	tmdb_id        INTEGER NOT NULL,
	title          TEXT NOT NULL DEFAULT '',
	year           INTEGER NOT NULL DEFAULT 0,
	poster_path    TEXT NOT NULL DEFAULT '',
	seasons_json   TEXT NOT NULL DEFAULT '[]',
	status         TEXT NOT NULL CHECK (status IN ('pending', 'searching', 'available', 'failed')),
	status_message TEXT NOT NULL DEFAULT '',
	requested_by   TEXT NOT NULL DEFAULT '',
	created_at     INTEGER NOT NULL,
	updated_at     INTEGER NOT NULL,
	UNIQUE (media_type, tmdb_id)
);
CREATE TABLE IF NOT EXISTS seerr_users (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS request_approvals (
	request_id INTEGER PRIMARY KEY,
	state      TEXT NOT NULL CHECK (state IN ('waiting', 'declined'))
);
CREATE TABLE IF NOT EXISTS seerr_settings (name TEXT PRIMARY KEY, value TEXT NOT NULL);
` + followSchema + anotherSchema

// MediaType is what a request is about.
type MediaType string

// The media types, as Seerr names them.
const (
	Movie MediaType = "movie"
	TV    MediaType = "tv"
)

func typeOf(series bool) MediaType {
	if series {
		return TV
	}
	return Movie
}

// Status is how far a request is.
type Status string

// The states of a request.
const (
	// Pending waits for a search.
	Pending Status = "pending"
	// Searching is being looked for, or was found and is on its way into the library.
	Searching Status = "searching"
	// Available is in the library.
	Available Status = "available"
	// Failed was not found. Kino looks again later.
	Failed Status = "failed"
	// Waiting needs the yes of an administrator before it is searched.
	Waiting Status = "waiting"
	// Declined was turned down by an administrator.
	Declined Status = "declined"
)

// ErrNotFound means there is no such request.
var ErrNotFound = errors.New("no such request")

// Season is one season of a request. Episodes is zero when nobody could tell how many it has.
type Season struct {
	Number   int `json:"number"`
	Episodes int `json:"episodes,omitempty"`
}

// Request is one title a person asked for. A series without seasons means the whole series.
type Request struct {
	ID         int64
	Type       MediaType
	TMDB       int
	Title      string
	Year       int
	PosterPath string
	Seasons    []Season
	Status     Status
	// Approval is Waiting or Declined while the request may not be searched, and empty otherwise.
	// Status shows it too, unless the title reached the library anyway.
	Approval Status
	Message  string
	// RequestedBy is the id of a user of the media server.
	RequestedBy string
	Created     time.Time
	Updated     time.Time
	// Future adds the seasons that come out later than it was turned on.
	Future bool
	// Another is set while a file other than these is looked for, for a film the library holds.
	Another []jfapi.TitleFile
	Progress

	futureSince time.Time
}

func (r Request) key() mediaKey { return mediaKey{r.Type, r.TMDB} }

type mediaKey struct {
	kind MediaType
	tmdb int
}

// store keeps the requests. It shares the database of the media server.
type store struct {
	db  *sql.DB
	now func() time.Time
}

func openStore(ctx context.Context, db *sql.DB) (*store, error) {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("apply request schema: %w", err)
	}
	return &store{db: db, now: time.Now}, nil
}

const columns = `id, media_type, tmdb_id, title, year, poster_path, seasons_json, status, status_message, requested_by, created_at, updated_at,
	COALESCE((SELECT state FROM request_approvals WHERE request_id=requests.id), ''),
	COALESCE((SELECT future FROM request_follows WHERE request_id=requests.id), 0),
	COALESCE((SELECT had_json FROM request_another WHERE request_id=requests.id), '')`

func scanRequest(row interface{ Scan(...any) error }) (Request, error) {
	var r Request
	var seasons, another string
	var created, updated, future int64
	err := row.Scan(&r.ID, &r.Type, &r.TMDB, &r.Title, &r.Year, &r.PosterPath, &seasons, &r.Status, &r.Message, &r.RequestedBy, &created, &updated, &r.Approval, &future, &another)
	if errors.Is(err, sql.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	r.Created, r.Updated = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
	r.Future, r.futureSince = future != 0, time.Unix(future, 0).UTC()
	if r.Approval != "" && r.Status != Available {
		r.Status = r.Approval
	}
	if another != "" {
		if err := json.Unmarshal([]byte(another), &r.Another); err != nil {
			return Request{}, err
		}
	}
	return r, json.Unmarshal([]byte(seasons), &r.Seasons)
}

// list returns every request, newest first.
func (s *store) list(ctx context.Context) ([]Request, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM requests ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) get(ctx context.Context, id int64) (Request, error) {
	return scanRequest(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM requests WHERE id=?`, id))
}

// asking says how a request is made.
type asking struct {
	// approve makes anything new wait for an administrator. Without it, asking approves.
	approve bool
	// again asks for files that were in the library before, or for another search.
	again bool
	// whole asks for the series and not for some of its seasons.
	whole bool
	// future decides about the seasons that come out later. Nil keeps what was decided before, and
	// follows a series that is asked for as a whole.
	future *bool
	// another are the files of a film that another one is asked beside. Empty asks for no such thing.
	another []jfapi.TitleFile
}

// save adds a request. There is one per title, so asking again adds the new seasons to it. inLibrary
// tells whether these seasons, or the film, are already there. fresh reports that something has to
// be looked for: the request is new, asks for more, failed before, or its files are gone.
func (s *store) save(ctx context.Context, want Request, how asking, inLibrary func([]Season) bool) (saved Request, fresh bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Request{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now().UTC().Truncate(time.Second)
	asked := numbersOf(want.Seasons)
	old, err := scanRequest(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM requests WHERE media_type=? AND tmdb_id=?`, want.Type, want.TMDB))
	switch {
	case errors.Is(err, ErrNotFound):
		want.Created = now
	case err != nil:
		return Request{}, false, err
	default:
		want.Seasons, want.RequestedBy, want.Created = mergeSeasons(old.Seasons, want.Seasons), old.RequestedBy, old.Created
	}
	want.Status = Pending
	if !how.again && inLibrary(want.Seasons) {
		want.Status = Available
	}
	// shortcut: more seasons put the whole title back to waiting, because there is one request per
	// title. Split requests by season if a search already under way must go on meanwhile.
	grew := old.ID == 0 || !slices.Equal(want.Seasons, old.Seasons)
	// More episodes of a season are not something new to approve. Files that are gone are.
	more := old.ID == 0 || !slices.Equal(numbersOf(want.Seasons), numbersOf(old.Seasons))
	want.Future = want.Type == TV && (old.Future || (how.whole && more))
	if how.future != nil {
		want.Future = want.Type == TV && *how.future
	}
	more = more || (want.Future && !old.Future)
	gone := how.again || (old.Status == Available && want.Status != Available)
	switch {
	case !how.approve || (want.Type == Movie && want.Status == Available):
		want.Approval = ""
	case more || gone || old.Approval == Declined:
		// This holds for seasons of the library too, because their next episodes are searched later.
		want.Approval = Waiting
	default:
		want.Approval = old.Approval
	}
	active := old.Status == Pending || old.Status == Searching || old.Status == Waiting
	if !grew && !how.again && want.Future == old.Future && want.Approval == old.Approval &&
		(want.Status == old.Status || (active && want.Status == Pending)) {
		return old, false, nil
	}
	seasons, err := seasonsJSON(want.Seasons)
	if err != nil {
		return Request{}, false, err
	}
	saved, err = scanRequest(tx.QueryRowContext(ctx, `
		INSERT INTO requests(media_type, tmdb_id, title, year, poster_path, seasons_json, status, status_message, requested_by, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(media_type, tmdb_id) DO UPDATE SET
			title=CASE WHEN excluded.title<>'' THEN excluded.title ELSE title END,
			year=CASE WHEN excluded.year<>0 THEN excluded.year ELSE year END,
			poster_path=CASE WHEN excluded.poster_path<>'' THEN excluded.poster_path ELSE poster_path END,
			seasons_json=excluded.seasons_json, status=excluded.status, status_message=excluded.status_message,
			updated_at=excluded.updated_at
		RETURNING `+columns,
		want.Type, want.TMDB, want.Title, want.Year, want.PosterPath, seasons, want.Status, want.Message, want.RequestedBy,
		want.Created.Unix(), now.Unix()))
	if err != nil {
		return Request{}, false, err
	}
	if want.Type == TV {
		if err := setFuture(ctx, tx, saved.ID, want.Future, now); err != nil {
			return Request{}, false, err
		}
	}
	if want.Approval == Waiting {
		err = hold(ctx, tx, saved.ID, old, asked)
	} else if err = setApproval(ctx, tx, saved.ID, want.Approval); err == nil && want.Approval == "" {
		err = forgetEpisodes(ctx, tx, saved.ID, asked)
	}
	if err != nil {
		return Request{}, false, err
	}
	if len(how.another) > 0 {
		if err := lookForAnother(ctx, tx, saved.ID, how.another); err != nil {
			return Request{}, false, err
		}
		saved.Another = how.another
	}
	// The row was read before its approval changed.
	saved.Approval, saved.Status, saved.Future = want.Approval, want.Status, want.Future
	if saved.Approval != "" && saved.Status != Available {
		saved.Status = saved.Approval
	}
	return saved, saved.Status == Pending, tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func setApproval(ctx context.Context, db execer, id int64, state Status) error {
	if state == "" {
		_, err := db.ExecContext(ctx, `DELETE FROM request_approvals WHERE request_id=?`, id)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO request_approvals(request_id, state) VALUES(?,?)
		ON CONFLICT(request_id) DO UPDATE SET state=excluded.state`, id, state)
	return err
}

// decide approves or declines a request that waits, or was declined. changed is false when there
// was nothing to decide. asked are the seasons an approval is about. Declining what was added to an
// approved request takes only that back.
func (s *store) decide(ctx context.Context, id int64, approve bool) (r Request, asked []int, changed bool, err error) {
	fail := func(err error) (Request, []int, bool, error) { return Request{}, nil, false, err }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	// The write comes first and says whether there was something to decide, so two answers at once
	// start one search.
	change := `UPDATE request_approvals SET state='declined' WHERE request_id=? AND state='waiting'`
	if approve {
		change = `DELETE FROM request_approvals WHERE request_id=?`
	}
	res, err := tx.ExecContext(ctx, change, id)
	if err != nil {
		return fail(err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fail(err)
	}
	if rows > 0 {
		// A search that failed or was under way before the request waited starts over.
		if _, err := tx.ExecContext(ctx, `UPDATE requests SET status=?, status_message='', updated_at=?
			WHERE id=? AND status<>'available'`, Pending, s.now().Unix(), id); err != nil {
			return fail(err)
		}
		if asked, err = settleHeld(ctx, tx, id, approve, s.now()); err != nil {
			return fail(err)
		}
	}
	r, err = scanRequest(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM requests WHERE id=?`, id))
	if err != nil {
		return fail(err)
	}
	return r, asked, rows > 0, tx.Commit()
}

const approvalSetting = "require_approval"

// approvalRequired reports that requests of people who are not administrators wait for one.
func (s *store) approvalRequired(ctx context.Context) (bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM seerr_settings WHERE name=?`, approvalSetting).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return value == "true", err
}

func (s *store) requireApproval(ctx context.Context, on bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO seerr_settings(name, value) VALUES(?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value`, approvalSetting, strconv.FormatBool(on))
	return err
}

func seasonsJSON(seasons []Season) (string, error) {
	if len(seasons) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(seasons)
	return string(raw), err
}

// mergeSeasons adds the seasons of a second request to those of the first. No seasons means the
// whole series, which already covers every other one.
func mergeSeasons(old, more []Season) []Season {
	if len(old) == 0 || len(more) == 0 {
		return nil
	}
	size := map[int]int{}
	for _, s := range slices.Concat(old, more) {
		size[s.Number] = max(size[s.Number], s.Episodes)
	}
	out := make([]Season, 0, len(size))
	for number, episodes := range size {
		out = append(out, Season{Number: number, Episodes: episodes})
	}
	slices.SortFunc(out, func(a, b Season) int { return a.Number - b.Number })
	return out
}

func numbersOf(seasons []Season) []int {
	var out []int
	for _, s := range seasons {
		out = append(out, s.Number)
	}
	return out
}

// setStatus moves a request on. One that is in the library stays there.
func (s *store) setStatus(ctx context.Context, key mediaKey, status Status, message string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE requests SET status=?, status_message=?, updated_at=?
		WHERE media_type=? AND tmdb_id=? AND status<>'available' AND (status<>? OR status_message<>?)`,
		status, message, s.now().Unix(), key.kind, key.tmdb, status, message)
	return err
}

// describe fills in the name of a request that was made while TMDB did not answer.
func (s *store) describe(ctx context.Context, r Request) error {
	seasons, err := seasonsJSON(r.Seasons)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE requests SET title=?, year=?, poster_path=?,
		seasons_json=CASE WHEN seasons_json='[]' THEN ? ELSE seasons_json END WHERE id=?`,
		r.Title, r.Year, r.PosterPath, seasons, r.ID)
	return err
}

func (s *store) wants(ctx context.Context, key mediaKey) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM requests WHERE media_type=? AND tmdb_id=?
		AND id NOT IN (SELECT request_id FROM request_approvals WHERE state='declined'))`, key.kind, key.tmdb).Scan(&found)
	return found, err
}

func (s *store) delete(ctx context.Context, id int64) error {
	for _, table := range []string{"request_approvals", "request_follows", "request_episodes", "request_another"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE request_id=?`, id); err != nil {
			return err
		}
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM requests WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// userNumber is the number Seerr clients know a user by. It is made once and then kept.
func (s *store) userNumber(ctx context.Context, userID string) (int64, error) {
	var n int64
	find := func() error {
		return s.db.QueryRowContext(ctx, `SELECT id FROM seerr_users WHERE user_id=?`, userID).Scan(&n)
	}
	if err := find(); !errors.Is(err, sql.ErrNoRows) {
		return n, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO seerr_users(user_id) VALUES(?) ON CONFLICT(user_id) DO NOTHING`, userID); err != nil {
		return 0, err
	}
	err := find()
	return n, err
}
