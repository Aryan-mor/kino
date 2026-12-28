package tgsearch

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// copyRec says which search copied a document, so a later refusal can be traced back to it.
// Docs are all the files that were copied together.
type copyRec struct {
	TMDB  int     `json:"tmdb"`
	Movie bool    `json:"movie"`
	Tag   string  `json:"tag"`
	Docs  []int64 `json:"docs"`
	// Marker is the mark of a copy on its way, when it is not the tag.
	Marker string `json:"marker,omitempty"`
}

func copyKey(docID int64) string { return "tgsearch.copy." + strconv.FormatInt(docID, 10) }

// refusedKey counts the refused copies of one film or episode.
func refusedKey(tag string) string { return "refused:" + naming.BaseTag(tag) }

// refusedTooOften stops a title whose files the library keeps turning down, so that they are not
// all copied into the channel one after the other. A person who asks again starts the count anew.
func (s *Service) refusedTooOften(ctx context.Context, tag string) bool {
	_, n := s.seenState(ctx, refusedKey(tag))
	// Only for a while after the last refusal, so that a good file posted later is still taken.
	if n < s.Limits.withDefaults().MaxCopyTries || !s.onItsWay(ctx, refusedKey(tag)) {
		return false
	}
	s.sawRefused = true
	return true
}

func (s *Service) noteCopy(ctx context.Context, q Query, tag string, docs ...int64) {
	if s.Store == nil {
		return
	}
	docs = slices.DeleteFunc(docs, func(id int64) bool { return id == 0 })
	rec := copyRec{TMDB: q.TMDB, Movie: q.Movie, Tag: tag, Docs: docs}
	if q.Another {
		rec.Marker = copiedKey(q)
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		s.warn("store copied file", err)
		return
	}
	for _, id := range docs {
		s.warn("store copied file", s.Store.SetStateValue(ctx, copyKey(id), string(raw)))
	}
}

// forgetCopy drops which search copied a document.
func (s *Service) forgetCopy(ctx context.Context, docID int64) {
	if s.Store != nil && docID != 0 {
		s.warn("forget copied file", s.Store.SetStateValue(ctx, copyKey(docID), ""))
	}
}

func (s *Service) copyOf(ctx context.Context, docID int64) (copyRec, bool) {
	var rec copyRec
	if s.Store == nil || docID == 0 {
		return rec, false
	}
	raw, err := s.Store.StateValue(ctx, copyKey(docID))
	if err != nil {
		s.warn("read copied file", err)
		return rec, false
	}
	return rec, raw != "" && json.Unmarshal([]byte(raw), &rec) == nil
}

// FileRefused tells the search that the library turned down a document. Only one that a search
// copied is passed on. It is safe to call from any goroutine and never blocks.
func (s *Service) FileRefused(ctx context.Context, docID int64) {
	if _, ours := s.copyOf(ctx, docID); !ours {
		return
	}
	// shortcut: a full channel drops the news and the title waits out intakeTime, store a queue
	// if that happens.
	select {
	case s.Refusals <- docID:
	default:
	}
}

// dropCopy makes the title of a refused copy due again, once nothing that came with it is left.
func (s *Service) dropCopy(ctx context.Context, docID int64, seen map[string]bool) {
	rec, ok := s.copyOf(ctx, docID)
	if !ok || slices.ContainsFunc(rec.Docs, func(id int64) bool { return !s.refused(ctx, id) }) {
		return
	}
	// A copy of several files is counted once, however many of them reported.
	for _, id := range rec.Docs {
		s.forgetCopy(ctx, id)
	}
	q := Query{TMDB: rec.TMDB, Movie: rec.Movie}
	s.forgetTag(ctx, rec.Tag, s.now())
	if rec.Marker != "" {
		s.forgetTag(ctx, rec.Marker, s.now())
	}
	s.markSeen(ctx, refusedKey(rec.Tag), catalog.SeenTried)
	s.makeDue(ctx, q)
	delete(seen, q.Text())
	if s.Log != nil {
		s.Log.Warn("the library refused a copied file, searching again", "tmdb", q.TMDB, "tag", rec.Tag)
	}
}

// withoutRefused drops the wanted files that the library turned down.
func (s *Service) withoutRefused(ctx context.Context, q Query, hits []tguser.SearchHit) []tguser.SearchHit {
	return slices.DeleteFunc(slices.Clone(hits), func(h tguser.SearchHit) bool {
		tag := tagOf(q, h.Caption)
		return tag != "" && q.wants(tag) && s.refused(ctx, h.DocID)
	})
}

// refused reports a document the library turned down. It is not copied again.
func (s *Service) refused(ctx context.Context, docID int64) bool {
	if s.Store == nil || docID == 0 {
		return false
	}
	no, err := s.Store.DocRefused(ctx, docID)
	if err != nil {
		s.warn("check a refused file", err)
		return false
	}
	s.sawRefused = s.sawRefused || no
	return no
}
