package catalog

import (
	"context"
	"database/sql"
	"errors"
)

// keptSchema holds the documents a person sent to a bot by hand. They stay in the library whatever
// the size and country choices say.
const keptSchema = `CREATE TABLE IF NOT EXISTS kept_docs (doc_id INTEGER PRIMARY KEY);
CREATE TABLE IF NOT EXISTS picked_docs (doc_id INTEGER PRIMARY KEY, tmdb_id INTEGER NOT NULL, folder TEXT NOT NULL);`

// KeepDoc protects a document from the size and country filters.
func (c *Catalog) KeepDoc(ctx context.Context, docID int64) error {
	_, err := c.db.ExecContext(ctx, `INSERT OR IGNORE INTO kept_docs(doc_id) VALUES(?)`, docID)
	return err
}

// PickDoc keeps a document a person picked as another file of a film, and remembers which film it
// is and the folder under Movies the film is in. An empty folder means the library lacks it.
func (c *Catalog) PickDoc(ctx context.Context, docID int64, tmdb int, folder string) error {
	if docID == 0 {
		return nil
	}
	if err := c.KeepDoc(ctx, docID); err != nil {
		return err
	}
	// A file that was removed can be picked again: its past in the inbox must not call it a duplicate.
	if _, err := c.db.ExecContext(ctx, `UPDATE inbox_files SET doc_id=0 WHERE doc_id=?1 AND state IN ('ready','duplicate')
		AND NOT EXISTS(SELECT 1 FROM files WHERE doc_id=?1)`, docID); err != nil {
		return err
	}
	_, err := c.db.ExecContext(ctx, `INSERT INTO picked_docs(doc_id, tmdb_id, folder) VALUES(?,?,?)
		ON CONFLICT(doc_id) DO UPDATE SET tmdb_id=excluded.tmdb_id, folder=excluded.folder`, docID, tmdb, folder)
	return err
}

// PickedDoc is what PickDoc remembered, or zero when nobody picked the document.
func (c *Catalog) PickedDoc(ctx context.Context, docID int64) (tmdb int, folder string, err error) {
	err = c.db.QueryRowContext(ctx, `SELECT tmdb_id, folder FROM picked_docs WHERE doc_id=?`, docID).Scan(&tmdb, &folder)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return tmdb, folder, err
}

// HoldsFile reports that the library has this document, or a file of this name and size, now.
// Unlike CopiedFile it forgets what was removed.
func (c *Catalog) HoldsFile(ctx context.Context, docID int64, name string, size int64) (bool, error) {
	var held bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM files
		WHERE (?1<>0 AND doc_id=?1) OR (?2<>'' AND file_name=?2 AND size=?3))`, docID, name, size).Scan(&held)
	return held, err
}

// DocKept reports that a person sent this document by hand.
func (c *Catalog) DocKept(ctx context.Context, docID int64) (bool, error) {
	var kept bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM kept_docs WHERE doc_id=?)`, docID).Scan(&kept)
	return kept, err
}

// PostOf returns the message that holds a document in the library channel, or zero. A post the
// filters kept out of the library counts too.
func (c *Catalog) PostOf(ctx context.Context, docID int64) (int, error) {
	var id int
	err := c.db.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT MAX(message_id) FROM files WHERE doc_id=?1),
		(SELECT MAX(ready_id) FROM inbox_files WHERE doc_id=?1 AND state='ready'), 0)`, docID).Scan(&id)
	return id, err
}
