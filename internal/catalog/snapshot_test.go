package catalog

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
)

func TestASnapshotIsAdoptedOnlyByItsChannel(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cat, err := Open(filepath.Join(dir, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	if err := cat.Put(ctx, media.File{MessageID: 1, ChannelID: 7, RelPath: "Movies/a.strm"}); err != nil {
		t.Fatal(err)
	}
	if err := cat.MarkProbed(ctx, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "copy.db")
	if err := cat.Snapshot(ctx, copied); err != nil {
		t.Fatal(err)
	}

	// A backup of an earlier version lacks the newest column.
	old, err := sql.Open("sqlite", copied)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`ALTER TABLE files DROP COLUMN subtitle_next`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	if err := AdoptSnapshot(ctx, copied, 8); err == nil {
		t.Error("another channel adopted it")
	}
	if err := AdoptSnapshot(ctx, copied, 7); err != nil {
		t.Fatal(err)
	}

	restored, err := Open(copied)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	got, err := restored.Get(ctx, 1)
	if err != nil || got.RelPath != "Movies/a.strm" || got.ProbedAt.Unix() > 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}
