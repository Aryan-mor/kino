package intake

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/fileid"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/media"
)

var errTimeout = fmt.Errorf("%w: rpc error code -503: Timeout", media.ErrDownload)

func TestAFailedMessageLookupDoesNotMakeAFileRest(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "The Matrix (1999).mkv", ""))
	svc := newInstall(t, w, 11, newKey(t))
	reads := 0
	svc.Fingerprint = func(context.Context, media.File) (fileid.Sample, error) {
		reads++
		return fileid.Sample{}, errors.New("channels.getMessages: rpc error code -503: Timeout")
	}
	passes(t, 3, svc)
	if reads < 2 {
		t.Fatalf("read %d times in 3 passes, the file must not rest", reads)
	}
}

func TestReadWaitGrowsAndThenDoubles(t *testing.T) {
	day := 24 * time.Hour
	want := []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour, 12 * time.Hour, day, 2 * day, 4 * day, 8 * day, 16 * day, 32 * day, 32 * day}
	for i, w := range want {
		if got := readWait(i + 1); got != w {
			t.Errorf("readWait(%d) = %v, want %v", i+1, got, w)
		}
	}
}

func TestAnUnreadableFileRestsAndIsNeverRejected(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "The Matrix (1999).mkv", ""))
	svc := newInstall(t, w, 11, newKey(t))
	reads, broken := 0, true
	svc.Fingerprint = func(_ context.Context, f media.File) (fileid.Sample, error) {
		reads++
		if broken {
			return fileid.Sample{}, errTimeout
		}
		return sampleOf(f), nil
	}
	passes(t, 3, svc)
	if reads != 1 {
		t.Fatalf("read %d times before the first rest was over", reads)
	}
	w.advance(11 * time.Minute)
	passes(t, 3, svc)
	w.advance(11 * time.Minute)
	passes(t, 3, svc)
	if reads != 2 {
		t.Fatalf("read %d times, the second rest is an hour", reads)
	}
	state, _, err := svc.Cat.InboxState(context.Background(), 10)
	if err != nil || state != "open" {
		t.Fatalf("state = %q %v", state, err)
	}
	broken = false
	w.advance(time.Hour)
	passes(t, 3, svc)
	if len(posts(w)) != 1 {
		t.Fatalf("not published once it could be read, state of %q", caption(w, 10))
	}
}

type brokenBlocks struct{ reads int }

func (b *brokenBlocks) FetchBlock(context.Context, int, int64, int64, int64) ([]byte, error) {
	b.reads++
	return nil, errTimeout
}

// A name that gives no size is measured from the file, before anything claims it.
func TestAFileThatCannotBeMeasuredRests(t *testing.T) {
	w := newWorld()
	w.put(film(10, 1000, "Show_S01E03_1080p_WEB_DL.mkv", ""))
	svc := newInstall(t, w, 11, newKey(t))
	set, err := indexqual.Parse("1080")
	if err != nil {
		t.Fatal(err)
	}
	blocks := &brokenBlocks{}
	svc.Sizes, svc.Blocks = func() indexqual.Set { return set }, blocks
	passes(t, 3, svc)
	if blocks.reads != 1 {
		t.Fatalf("read %d times before the first rest was over", blocks.reads)
	}
	state, _, err := svc.Cat.InboxState(context.Background(), 10)
	if err != nil || state != "open" {
		t.Fatalf("state = %q %v", state, err)
	}
}
