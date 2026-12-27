package catalog

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
)

func TestSwitchSubtitleLanguages(t *testing.T) {
	ctx := context.Background()
	c, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Put(ctx, media.File{MessageID: 1, RelPath: "a", Date: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSubtitleOutcome(ctx, 1, "online"); err != nil {
		t.Fatal(err)
	}
	outcome := func() string {
		f, err := c.Get(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return f.SubtitleOutcome
	}

	// A first setting keeps the work done before the setting existed.
	if changed, err := c.SwitchSubtitleLanguages(ctx, "fa"); err != nil || changed || outcome() != "online" {
		t.Fatalf("first: %v, %v, %q", changed, err, outcome())
	}
	if changed, err := c.SwitchSubtitleLanguages(ctx, "fa"); err != nil || changed {
		t.Fatalf("same: %v, %v", changed, err)
	}
	if changed, err := c.SwitchSubtitleLanguages(ctx, "fa", "de"); err != nil || !changed || outcome() != "" {
		t.Errorf("a second language: changed=%v err=%v outcome=%q", changed, err, outcome())
	}
	if changed, err := c.SwitchSubtitleLanguages(ctx, "de", "fa"); err != nil || changed {
		t.Errorf("another order: changed=%v err=%v", changed, err)
	}
	if changed, err := c.SwitchSubtitleLanguages(ctx, "de"); err != nil || !changed || outcome() != "" {
		t.Fatalf("changed: %v, %v, %q", changed, err, outcome())
	}
}

func TestExtractPendingStartsWithTheNewestPost(t *testing.T) {
	ctx := context.Background()
	c, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for id := 1; id <= 4; id++ {
		f := media.File{MessageID: id, DocID: int64(id * 10), RelPath: "Movies/" + string(rune('a'+id)), Date: time.Unix(1, 0)}
		if err := c.Put(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := c.MarkProbed(ctx, id, time.Unix(2, 0)); err != nil {
			t.Fatal(err)
		}
	}
	// A file sent to a bot by hand still comes before everything else.
	if err := c.KeepDoc(ctx, 20); err != nil {
		t.Fatal(err)
	}
	files, err := c.ExtractPending(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, f := range files {
		got = append(got, f.MessageID)
	}
	if want := []int{2, 4, 3, 1}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestHeldMessagesAreListedAndReleased(t *testing.T) {
	ctx := context.Background()
	c, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.HoldMsg(ctx, 9); err != nil {
		t.Fatal(err)
	}
	held, err := c.MsgHeld(ctx, 9)
	if err != nil || !held {
		t.Fatalf("held=%v err=%v", held, err)
	}
	ids, err := c.HeldMsgs(ctx)
	if err != nil || len(ids) != 1 || ids[0] != 9 {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if err := c.ReleaseMsg(ctx, 9); err != nil {
		t.Fatal(err)
	}
	held, err = c.MsgHeld(ctx, 9)
	if err != nil || held {
		t.Fatalf("after release held=%v err=%v", held, err)
	}
}

func TestAMeasuredDurationWinsOverTelegrams(t *testing.T) {
	ctx := context.Background()
	c, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	put := func(doc int64, seconds, want int) {
		t.Helper()
		if err := c.Put(ctx, media.File{MessageID: 1, DocID: doc, DurationSeconds: seconds, Date: time.Unix(1, 0)}); err != nil {
			t.Fatal(err)
		}
		if f, err := c.Get(ctx, 1); err != nil || f.DurationSeconds != want {
			t.Errorf("doc %d with %d s is kept as %d s, %v", doc, seconds, f.DurationSeconds, err)
		}
	}
	put(7, 100, 100)
	if err := c.SetDuration(ctx, 1, 90); err != nil {
		t.Fatal(err)
	}
	put(7, 100, 90)
	put(8, 50, 50) // another document, so the measurement is gone
}
