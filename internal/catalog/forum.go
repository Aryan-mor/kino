package catalog

import (
	"context"
	"database/sql"
	"errors"
)

const forumSchema = `
DROP TABLE IF EXISTS forum_claims;
CREATE TABLE IF NOT EXISTS inbox_files (
	message_id INTEGER PRIMARY KEY,
	state TEXT NOT NULL,
	ready_id INTEGER NOT NULL DEFAULT 0,
	doc_id INTEGER NOT NULL DEFAULT 0
);
`

// InboxState returns the pipeline state of one inbox message. An unknown id has an empty state.
func (c *Catalog) InboxState(ctx context.Context, messageID int) (string, int, error) {
	var state string
	var ready int
	err := c.db.QueryRowContext(ctx, `SELECT state, ready_id FROM inbox_files WHERE message_id=?`, messageID).Scan(&state, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	return state, ready, err
}

// SetInbox records how far an inbox file has gone. readyID is the Ready message, or zero.
// A docID of zero leaves a document id already stored.
func (c *Catalog) SetInbox(ctx context.Context, messageID int, state string, readyID int, docID int64) error {
	_, err := c.db.ExecContext(ctx, `INSERT INTO inbox_files (message_id, state, ready_id, doc_id) VALUES (?,?,?,?)
		ON CONFLICT(message_id) DO UPDATE SET state=excluded.state, ready_id=excluded.ready_id,
			doc_id=CASE WHEN excluded.doc_id=0 THEN inbox_files.doc_id ELSE excluded.doc_id END`,
		messageID, state, readyID, docID)
	return err
}

// CloseInboxDoc marks open inbox rows that carry this document as already published.
// It returns their message ids.
func (c *Catalog) CloseInboxDoc(ctx context.Context, docID int64) ([]int, error) {
	if docID == 0 {
		return nil, nil
	}
	rows, err := c.db.QueryContext(ctx, `SELECT message_id FROM inbox_files WHERE doc_id=? AND state='open'`, docID)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	_, err = c.db.ExecContext(ctx, `UPDATE inbox_files SET state='duplicate' WHERE doc_id=? AND state='open'`, docID)
	return ids, err
}

// InboxAfter lists up to limit message ids in state, strictly after after, oldest first.
func (c *Catalog) InboxAfter(ctx context.Context, state string, after, limit int) ([]int, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT message_id FROM inbox_files WHERE state=? AND message_id>? ORDER BY message_id LIMIT ?`, state, after, limit)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// InboxBefore lists up to limit message ids in state, strictly before before, newest first.
func (c *Catalog) InboxBefore(ctx context.Context, state string, before, limit int) ([]int, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT message_id FROM inbox_files WHERE state=? AND message_id<? ORDER BY message_id DESC LIMIT ?`, state, before, limit)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// MoveInbox puts every inbox file in one state into another, and returns how many moved.
func (c *Catalog) MoveInbox(ctx context.Context, from, to string) (int64, error) {
	res, err := c.db.ExecContext(ctx, `UPDATE inbox_files SET state=? WHERE state=?`, to, from)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanIDs(rows *sql.Rows) ([]int, error) {
	defer rows.Close()
	var out []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// OpenInbox lists inbox files that still need a decision.
func (c *Catalog) OpenInbox(ctx context.Context) ([]int, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT message_id FROM inbox_files WHERE state=? ORDER BY message_id DESC`, "open")
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// DocRefused reports a document the library turned down: an inbox file with it was rejected or
// skipped, and no other one is waiting, published or indexed.
func (c *Catalog) DocRefused(ctx context.Context, docID int64) (bool, error) {
	if docID == 0 {
		return false, nil
	}
	var refused bool
	err := c.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM inbox_files WHERE doc_id=? AND state IN ('rejected','skipped'))
		AND NOT EXISTS(SELECT 1 FROM inbox_files WHERE doc_id=? AND state IN ('open','ready','duplicate'))
		AND NOT EXISTS(SELECT 1 FROM files WHERE doc_id=?)`, docID, docID, docID).Scan(&refused)
	return refused, err
}

// InboxRefused reports a channel message the library rejected or skipped.
func (c *Catalog) InboxRefused(ctx context.Context, messageID int) bool {
	state, _, err := c.InboxState(ctx, messageID)
	return err == nil && (state == "rejected" || state == "skipped")
}

// DocPublished reports that a Telegram document is already in the library: either the indexer has
// it from a verified Ready post, or an inbox file with it was published or closed as a duplicate.
// A document id stays the same when Telegram copies a file, so this finds every copy.
func (c *Catalog) DocPublished(ctx context.Context, docID int64) (bool, error) {
	if docID == 0 {
		return false, nil
	}
	var n int
	err := c.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM files WHERE doc_id=?) +
		(SELECT COUNT(*) FROM inbox_files WHERE doc_id=? AND state IN ('ready','duplicate'))`, docID, docID).Scan(&n)
	return n > 0, err
}

// CopiesOfPost lists the inbox posts that hold the same video as a library post: the one it was made
// from, and copies sent again. Posts that are in the library themselves are not among them.
func (c *Catalog) CopiesOfPost(ctx context.Context, readyID int, docID int64) ([]int, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT message_id FROM inbox_files
		WHERE (ready_id=?1 OR (?2<>0 AND doc_id=?2))
		AND message_id<>?1 AND message_id NOT IN (SELECT message_id FROM files)
		ORDER BY message_id`, readyID, docID)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// ForgetPublished marks the inbox rows of a deleted video as gone, so that the same video is taken
// up again when somebody sends it later.
func (c *Catalog) ForgetPublished(ctx context.Context, readyID int, docID int64) error {
	_, err := c.db.ExecContext(ctx, `UPDATE inbox_files SET state='gone', ready_id=0
		WHERE ready_id=?1 OR (?2<>0 AND doc_id=?2)`, readyID, docID)
	return err
}

// SetCaption keeps a row's caption in step with the message, after a bot edited it.
func (c *Catalog) SetCaption(ctx context.Context, messageID int, caption string) error {
	_, err := c.db.ExecContext(ctx, `UPDATE files SET caption=? WHERE message_id=?`, caption, messageID)
	return err
}
