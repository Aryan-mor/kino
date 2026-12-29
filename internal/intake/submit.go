package intake

import (
	"context"
	"errors"
	"fmt"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/sign"
)

// ErrGone means the post is no longer in the channel.
var ErrGone = errors.New("the post is not in the channel")

// RawCaption is caption as a file waits in the channel: under review, so other installations and
// people see that a bot has it.
func RawCaption(caption string) string { return sign.WithHeader(sign.StatusReview, "", "", caption) }

// Submit posts a file a person sent by hand and signs that same post at once, ahead of the queue.
// post puts it in the channel under RawCaption(caption), which must name its TMDB id. When signing
// fails the post stays, and the queue finishes it like any other raw file.
func (s *Service) Submit(ctx context.Context, docID int64, caption string, post func(ctx context.Context) (int, error)) (media.File, error) {
	defer s.hold(docID)()
	id, err := post(ctx)
	if err != nil {
		return media.File{}, err
	}
	if err := s.Cat.SetInbox(ctx, id, "open", 0, docID); err != nil {
		return media.File{}, err
	}
	return s.Retitle(ctx, id, caption)
}

// Retitle signs a post in place as the title that caption names. It is how a file that was filed
// under the wrong title is corrected.
func (s *Service) Retitle(ctx context.Context, messageID int, caption string) (media.File, error) {
	file, err := s.fresh(ctx, messageID)
	if err != nil {
		return media.File{}, err
	}
	if file == nil {
		return media.File{}, fmt.Errorf("%w: message %d", ErrGone, messageID)
	}
	was := file.Caption
	file.Caption = caption
	meta, why, err := s.describe(ctx, file)
	if err != nil {
		return media.File{}, err
	}
	if why != "" {
		return media.File{}, fmt.Errorf("message %d cannot be published: %s", messageID, why)
	}
	next := s.caption(ctx, file, s.stamp(file, meta))
	if err := s.write(ctx, messageID, was, next); err != nil {
		return media.File{}, err
	}
	file.Caption = sign.Fit(next)
	s.log().Info("published by hand", "message", messageID, "tmdb", meta.TMDB)
	return *file, s.Cat.SetInbox(ctx, messageID, "ready", messageID, file.DocID)
}

// stamp fills the fields that say which document this is and how far it has come.
func (s *Service) stamp(file *media.File, meta sign.Meta) sign.Meta {
	meta.DocID, meta.Size, meta.Subs = file.DocID, file.Size, "no"
	meta.Status = sign.StatusReady
	if s.Subtitles && (s.Extracts == nil || s.Extracts(*file)) {
		meta.Status = sign.StatusSubtitles
	}
	return meta
}

// hold keeps the queue away from a document while somebody works on it. The result lets it go.
func (s *Service) hold(docID int64) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held == nil {
		s.held = map[int64]bool{}
	}
	s.held[docID] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.held, docID)
	}
}

func (s *Service) isHeld(docID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held[docID]
}
