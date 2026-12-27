package catalog

import (
	"context"
	"database/sql"
	"errors"
)

// A row is never deleted: its id is how the index share list knows it, so the id must not change.
const subtitlePostsSchema = `
CREATE TABLE IF NOT EXISTS subtitle_posts (
	id         INTEGER PRIMARY KEY,
	hash       TEXT    NOT NULL UNIQUE,
	message_id INTEGER NOT NULL,
	username   TEXT    NOT NULL,
	tag        TEXT    NOT NULL
);
`

// SubtitlePost is a subtitle posted to the public channel of this installation.
type SubtitlePost struct {
	// Hash names what was posted, so the same is not posted twice.
	Hash      string
	MessageID int
	Username  string
	Tag       string
}

// SubtitlePosted reports that a subtitle was posted already.
func (c *Catalog) SubtitlePosted(ctx context.Context, hash string) (bool, error) {
	var one int
	err := c.db.QueryRowContext(ctx, `SELECT 1 FROM subtitle_posts WHERE hash = ?`, hash).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// AddSubtitlePost records a post, which also queues its link for the hashtag index.
func (c *Catalog) AddSubtitlePost(ctx context.Context, p SubtitlePost) error {
	_, err := c.db.ExecContext(ctx, `INSERT OR IGNORE INTO subtitle_posts (hash, message_id, username, tag) VALUES (?,?,?,?)`,
		p.Hash, p.MessageID, p.Username, p.Tag)
	return err
}
