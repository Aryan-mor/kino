package jfapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database driver
)

const storeSchema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users (
	id            TEXT PRIMARY KEY,
	name          TEXT NOT NULL COLLATE NOCASE UNIQUE,
	password_hash TEXT NOT NULL,
	is_admin      INTEGER NOT NULL,
	created_at    INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens (
	token_hash   TEXT PRIMARY KEY,
	user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	device_id    TEXT NOT NULL,
	device_name  TEXT NOT NULL,
	client       TEXT NOT NULL,
	version      TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS tokens_user ON tokens(user_id, device_id);
CREATE TABLE IF NOT EXISTS playback (
	user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	item_id        TEXT NOT NULL,
	position_ticks INTEGER NOT NULL DEFAULT 0,
	played         INTEGER NOT NULL DEFAULT 0,
	play_count     INTEGER NOT NULL DEFAULT 0,
	last_played_at INTEGER NOT NULL DEFAULT 0,
	favorite       INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, item_id)
);
CREATE TABLE IF NOT EXISTS waiting_favorites (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	series  INTEGER NOT NULL,
	tmdb    INTEGER NOT NULL,
	PRIMARY KEY (user_id, series, tmdb)
);
CREATE TABLE IF NOT EXISTS playlists (
	id         TEXT PRIMARY KEY,
	user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS playlists_user ON playlists(user_id);
CREATE TABLE IF NOT EXISTS playlist_items (
	playlist_id TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
	item_id     TEXT NOT NULL,
	position    INTEGER NOT NULL,
	PRIMARY KEY (playlist_id, item_id)
);
CREATE TABLE IF NOT EXISTS collections (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS collection_items (
	collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
	item_id       TEXT NOT NULL,
	PRIMARY KEY (collection_id, item_id)
);
CREATE TABLE IF NOT EXISTS metadata (
	key        TEXT PRIMARY KEY,
	data       TEXT NOT NULL,
	fetched_at INTEGER NOT NULL
);
`

// seenEvery is how stale the last use of a token may get, so a request does not always write.
const seenEvery = 5 * time.Minute

var (
	// ErrUserExists means the name is taken.
	ErrUserExists = errors.New("a user with this name exists")
	// ErrBadLogin means the name or the password is wrong. It does not say which.
	ErrBadLogin = errors.New("wrong user name or password")
	// ErrLocked means too many wrong passwords in a row.
	ErrLocked     = errors.New("too many wrong passwords, wait a minute")
	errNoPassword = errors.New("a user needs a name and a password")
	// ErrNoUser means there is no such account.
	ErrNoUser = errors.New("no such user")
	// ErrLastAdmin means a change would leave nobody who may manage the server.
	ErrLastAdmin = errors.New("the last administrator has to stay one")
	// ErrNoToken means a token is missing or unknown.
	ErrNoToken = errors.New("unknown token")
)

// User is an account of the media server.
type User struct {
	ID      string
	Name    string
	Admin   bool
	Created time.Time
}

// Device describes the app that signed in.
type Device struct {
	ID, Name, Client, Version string
}

// PlayState is what one user did with one item.
type PlayState struct {
	PositionTicks int64
	Played        bool
	PlayCount     int
	LastPlayed    time.Time // zero when never played
	Favorite      bool
}

// Store holds the users, their tokens and what they watched.
type Store struct{ db *sql.DB }

// OpenStore creates or opens the database at path.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(storeSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB is the open database. A package that keeps more about these users puts its own tables there.
func (s *Store) DB() *sql.DB { return s.db }

func randomHex(bytes int) string {
	b := make([]byte, bytes)
	// crypto/rand.Read never returns an error. It ends the program when the system has no randomness.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// secret returns a random value that is made once and then kept.
func (s *Store) secret(ctx context.Context, key string) (string, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO settings(key, value) VALUES(?, ?)`, key, randomHex(16)); err != nil {
		return "", err
	}
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	return v, err
}

const userColumns = `id, name, is_admin, created_at`

func scanUser(row interface{ Scan(...any) error }, more ...any) (User, error) {
	var u User
	var created int64
	err := row.Scan(append([]any{&u.ID, &u.Name, &u.Admin, &created}, more...)...)
	u.Created = time.Unix(created, 0).UTC()
	return u, err
}

// CreateUser adds an account.
func (s *Store) CreateUser(ctx context.Context, name, password string, admin bool) (User, error) {
	name = strings.TrimSpace(name)
	if name == "" || password == "" {
		return User{}, errNoPassword
	}
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}
	u := User{ID: randomHex(16), Name: name, Admin: admin, Created: time.Now().UTC().Truncate(time.Second)}
	res, err := s.db.ExecContext(ctx, `INSERT INTO users(id, name, password_hash, is_admin, created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(name) DO NOTHING`, u.ID, u.Name, hash, u.Admin, u.Created.Unix())
	if err != nil {
		return User{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, err
	} else if n == 0 {
		return User{}, ErrUserExists
	}
	return u, nil
}

// Users lists every account, oldest first.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY created_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CheckPassword returns the account when the password is right, and ErrBadLogin otherwise.
func (s *Store) CheckPassword(ctx context.Context, name, password string) (User, error) {
	var hash string
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+`, password_hash FROM users WHERE name=?`, strings.TrimSpace(name)), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		// The same work as for a real user, so the answer time does not tell which names exist.
		verifyPassword(password, unknownUserHash())
		return User{}, ErrBadLogin
	}
	if err != nil {
		return User{}, err
	}
	if !verifyPassword(password, hash) {
		return User{}, ErrBadLogin
	}
	return u, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IssueToken signs a device in. An earlier token of the same user and device stops working. Only a
// hash of the token is kept.
func (s *Store) IssueToken(ctx context.Context, userID string, d Device) (string, error) {
	token := randomHex(16)
	now := time.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if d.ID != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE user_id=? AND device_id=?`, userID, d.ID); err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tokens(token_hash, user_id, device_id, device_name, client, version, created_at, last_seen_at)
		VALUES(?,?,?,?,?,?,?,?)`, tokenHash(token), userID, d.ID, d.Name, d.Client, d.Version, now, now); err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// UserByToken returns who a token belongs to, and the device it was made for.
func (s *Store) UserByToken(ctx context.Context, token string) (User, Device, error) {
	var d Device
	var seen int64
	hash := tokenHash(token)
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT u.id, u.name, u.is_admin, u.created_at,
		t.device_id, t.device_name, t.client, t.version, t.last_seen_at
		FROM tokens t JOIN users u ON u.id=t.user_id WHERE t.token_hash=?`, hash), &d.ID, &d.Name, &d.Client, &d.Version, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Device{}, ErrNoToken
	}
	if err != nil {
		return User{}, Device{}, err
	}
	if now := time.Now(); now.Sub(time.Unix(seen, 0)) > seenEvery {
		if _, err := s.db.ExecContext(ctx, `UPDATE tokens SET last_seen_at=? WHERE token_hash=?`, now.Unix(), hash); err != nil {
			return User{}, Device{}, err
		}
	}
	return u, d, nil
}

// RevokeToken signs a device out.
func (s *Store) RevokeToken(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE token_hash=?`, tokenHash(token))
	return err
}

// PlayStates returns everything a user played or marked, by item id.
func (s *Store) PlayStates(ctx context.Context, userID string) (map[string]PlayState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, position_ticks, played, play_count, last_played_at, favorite
		FROM playback WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PlayState{}
	for rows.Next() {
		var id string
		var p PlayState
		var last int64
		if err := rows.Scan(&id, &p.PositionTicks, &p.Played, &p.PlayCount, &last, &p.Favorite); err != nil {
			return nil, err
		}
		if last > 0 {
			p.LastPlayed = time.Unix(last, 0).UTC()
		}
		out[id] = p
	}
	return out, rows.Err()
}

// UpdatePlayState changes the state of some items in one step.
func (s *Store) UpdatePlayState(ctx context.Context, userID string, itemIDs []string, change func(*PlayState)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range itemIDs {
		var p PlayState
		var last int64
		err := tx.QueryRowContext(ctx, `SELECT position_ticks, played, play_count, last_played_at, favorite
			FROM playback WHERE user_id=? AND item_id=?`, userID, id).Scan(&p.PositionTicks, &p.Played, &p.PlayCount, &last, &p.Favorite)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if last > 0 {
			p.LastPlayed = time.Unix(last, 0).UTC()
		}
		change(&p)
		last = 0
		if !p.LastPlayed.IsZero() {
			last = p.LastPlayed.Unix()
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO playback(user_id, item_id, position_ticks, played, play_count, last_played_at, favorite)
			VALUES(?,?,?,?,?,?,?)`, userID, id, p.PositionTicks, p.Played, p.PlayCount, last, p.Favorite); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// favoriteItems lists the items any user marked.
func (s *Store) favoriteItems(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT item_id FROM playback WHERE favorite=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) loadMetadata(ctx context.Context, each func(key, data string, fetched time.Time)) error {
	rows, err := s.db.QueryContext(ctx, `SELECT key, data, fetched_at FROM metadata`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, data string
		var at int64
		if err := rows.Scan(&key, &data, &at); err != nil {
			return err
		}
		each(key, data, time.Unix(at, 0))
	}
	return rows.Err()
}

func (s *Store) saveMetadata(ctx context.Context, key, data string, fetched time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO metadata(key, data, fetched_at) VALUES(?,?,?)`, key, data, fetched.Unix())
	return err
}
