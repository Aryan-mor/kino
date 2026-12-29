package tgsearch

import (
	"context"
	"slices"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tguser"
)

func (s *Service) keptSizes() indexqual.Set {
	if s.Sizes == nil {
		return indexqual.Set{}
	}
	return s.Sizes()
}

// leftOut reports a file the library would not keep, by its name or picture size, so that it is not
// copied only to be dropped. A file that says neither is copied, and the library measures it.
func (s *Service) leftOut(h tguser.SearchHit) bool {
	if s.sizes.Forwards(h.Name, h.Caption, h.Width, h.Height) {
		return false
	}
	s.sawLeftOut = true
	return true
}

// withoutLeftOut drops the wanted files the library would not keep. A film or episode that is
// already copied keeps its hits, which say that it is on its way.
func (s *Service) withoutLeftOut(ctx context.Context, q Query, hits []tguser.SearchHit) []tguser.SearchHit {
	done := func(tag string) bool {
		st, _ := s.seenState(ctx, tag)
		return st == catalog.SeenDone
	}
	return slices.DeleteFunc(slices.Clone(hits), func(h tguser.SearchHit) bool {
		tag := tagOf(q, h.Caption)
		if tag == "" || !q.wants(tag) || done(tag) || (!q.Movie && done(naming.BaseTag(tag))) {
			return false
		}
		return s.leftOut(h)
	})
}
