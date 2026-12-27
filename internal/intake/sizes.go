package intake

import (
	"context"
	"math"
	"strconv"

	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/media"
)

const (
	// stateSkipped is a file outside the sizes the library keeps. It opens again when they change.
	stateSkipped = "skipped"
	// sizesKey is the choice the queue was last sifted for. siftKey is the lowest id sifted so far.
	sizesKey = "inbox.sizes"
	siftKey  = "inbox.sizes_at"
	// siftBatches is how many batches of waiting files one pass sifts.
	siftBatches = 20
)

func (s *Service) sizes() indexqual.Set {
	if s.Sizes == nil {
		return indexqual.Set{}
	}
	return s.Sizes()
}

// wrongSize reports that the name or the message already says this file is outside the sizes kept.
// A file a person sent by hand is never wrong.
func (s *Service) wrongSize(ctx context.Context, f *media.File) (bool, error) {
	if s.sizes().Forwards(f.FileName, f.Caption, f.Width, f.Height) {
		return false, nil
	}
	kept, err := s.Cat.DocKept(ctx, f.DocID)
	return !kept, err
}

// skipSize closes a file the library would not keep. measured is true when that took a read.
func (s *Service) skipSize(ctx context.Context, f *media.File) (skip, measured bool, err error) {
	if f.Kept, err = s.Cat.DocKept(ctx, f.DocID); err != nil {
		return false, false, err
	}
	got, err := s.sizes().Decide(ctx, s.Blocks, f)
	if err != nil {
		return false, false, readFailure(err)
	}
	if !got.Skip {
		return false, got.Measured, nil
	}
	s.log().Info("skipped size", "message", f.MessageID, "file", f.FileName)
	return true, got.Measured, s.setInbox(ctx, f.MessageID, stateSkipped, f.DocID)
}

// sift drops unwanted sizes from the files that were queued before the list was set or changed. It
// reads a hundred messages per call, so a long queue does not cost one call per file. New files are
// checked as they are queued.
func (s *Service) sift(ctx context.Context) error {
	sel := s.sizes()
	before, err := s.siftFrom(ctx, sel.Key())
	if err != nil || before <= 0 {
		return err
	}
	if sel.All() {
		return s.Cat.SetStateValue(ctx, siftKey, "0")
	}
	skipped := 0
	for range siftBatches {
		ids, err := s.Cat.InboxBefore(ctx, "open", before, batchSize)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			before = 0
			break
		}
		n, err := s.siftBatch(ctx, ids)
		if err != nil {
			return err
		}
		skipped += n
		before = ids[len(ids)-1]
		if err := s.Cat.SetStateValue(ctx, siftKey, strconv.Itoa(before)); err != nil {
			return err
		}
	}
	if skipped > 0 {
		s.log().Info("dropped unwanted sizes from the queue", "files", skipped, "done", before == 0)
	}
	return s.Cat.SetStateValue(ctx, siftKey, strconv.Itoa(before))
}

// siftFrom is the id to go on from, or zero when the queue is sifted. A changed choice opens the
// skipped files again and starts over.
func (s *Service) siftFrom(ctx context.Context, key string) (int, error) {
	stored, err := s.Cat.StateValue(ctx, sizesKey)
	if err != nil {
		return 0, err
	}
	if stored != key {
		if _, err := s.Cat.MoveInbox(ctx, stateSkipped, "open"); err != nil {
			return 0, err
		}
		if err := s.Cat.SetStateValue(ctx, siftKey, strconv.Itoa(math.MaxInt32)); err != nil {
			return 0, err
		}
		return math.MaxInt32, s.Cat.SetStateValue(ctx, sizesKey, key)
	}
	raw, err := s.Cat.StateValue(ctx, siftKey)
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(raw)
	return n, nil
}

func (s *Service) siftBatch(ctx context.Context, ids []int) (skipped int, err error) {
	msgs, err := s.TG.Messages(ctx, ids)
	if err != nil {
		return 0, err
	}
	for _, m := range msgs {
		if m.File == nil {
			continue
		}
		if wrong, err := s.wrongSize(ctx, m.File); err != nil {
			return skipped, err
		} else if !wrong {
			continue
		}
		if err := s.Cat.SetInbox(ctx, m.ID, stateSkipped, 0, m.File.DocID); err != nil {
			return skipped, err
		}
		skipped++
	}
	return skipped, nil
}
