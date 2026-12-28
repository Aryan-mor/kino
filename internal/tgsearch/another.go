package tgsearch

import (
	"context"
	"fmt"
	"slices"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// FileID names one file, by its document or by its name and size.
type FileID struct {
	Doc  int64
	Name string
	Size int64
}

// Shelf is the library, as far as a search for another file of a film needs it.
type Shelf interface {
	HoldsFile(ctx context.Context, docID int64, name string, size int64) (bool, error)
	// Keep notes which film a file is before it is copied, so it is put beside the film.
	Keep(ctx context.Context, tmdb int, docID int64) error
}

// copiedKey marks in the search state that a file of q is on its way. A film another file is looked
// for has a mark per set of files it had. Asking for a request at once searches it twice, and that
// mark outlives the second search, while a later wish, with one more file, starts clear.
func copiedKey(q Query) string {
	if !q.Another {
		return q.Text()
	}
	docs := make([]int64, len(q.Held))
	for i, h := range q.Held {
		docs[i] = h.Doc
	}
	slices.Sort(docs)
	return fmt.Sprint("another:", q.Text(), docs)
}

// searchAnother copies one file of a film that the library never had, when there is one.
func (s *Service) searchAnother(ctx context.Context, q Query, searches, copied *int) (Outcome, []stepNote) {
	if s.Shelf == nil || s.refusedTooOften(ctx, q.Text()) {
		return Missing, nil
	}
	// One at a time: until it arrives, the request looks as if nothing was found yet.
	if s.onItsWay(ctx, copiedKey(q)) {
		return Have, nil
	}
	hits, err := s.Find(ctx, q)
	if err != nil {
		s.searchFailed(err)
		return Stopped, nil
	}
	before := *copied
	stop := s.copyAnother(ctx, q, hits, copied)
	notes := []stepNote{{"another", len(hits), *copied > before}}
	if !stop && *copied == before {
		var found int
		found, stop = s.searchNews(ctx, q, searches, copied)
		notes = append(notes, stepNote{"news", found, *copied > before})
	}
	return outcomeOf(*copied > before, false, stop), notes
}

// copyAnother copies the best hit that is another file. stop is true when Telegram asked to wait.
func (s *Service) copyAnother(ctx context.Context, q Query, hits []tguser.SearchHit, copied *int) (stop bool) {
	score := func(h tguser.SearchHit) int { return s.getTrust(catalog.TrustChannel, channelKey(h.ChannelID)).Points }
	hits = slices.Clone(hits)
	slices.SortStableFunc(hits, func(a, b tguser.SearchHit) int {
		switch {
		case better(a, b, score):
			return -1
		case better(b, a, score):
			return 1
		default:
			return 0
		}
	})
	maxTries := s.Limits.withDefaults().MaxCopyTries
	for _, hit := range hits {
		if s.gaveUp(ctx, hit, maxTries) || !s.isAnother(ctx, q, FileID{hit.DocID, hit.Name, hit.Size}, hit.Caption) {
			continue
		}
		if err := s.Shelf.Keep(ctx, q.TMDB, hit.DocID); err != nil {
			s.warn("note the film of a file", err)
			return false
		}
		s.noteCopy(ctx, q, q.Text(), hit.DocID)
		err := s.TG.Copy(ctx, tguser.SourceRef{ChannelID: hit.ChannelID, AccessHash: hit.AccessHash}, s.withSubtitle(ctx, hit))
		if err != nil {
			s.forgetCopy(ctx, hit.DocID)
			if s.flooded(err) {
				return true
			}
			s.warn("copy another file", err)
			s.markSeen(ctx, hitKey(hit), catalog.SeenTried)
			continue
		}
		s.markSeen(ctx, copiedKey(q), catalog.SeenDone)
		*copied++
		s.scanLibrary()
		if s.Log != nil {
			s.Log.Info("copied another file of a film", "tmdb", q.TMDB, "channel", hit.ChannelID)
		}
		return false
	}
	return false
}

// keepOne is the first of the files a bot sent, noted as a file of the film.
func (s *Service) keepOne(ctx context.Context, q Query, posts []tguser.Post) []tguser.Post {
	for _, p := range posts {
		err := s.Shelf.Keep(ctx, q.TMDB, p.DocID)
		if err == nil {
			return []tguser.Post{p}
		}
		s.warn("note the film of a file", err)
	}
	return nil
}

// isAnother reports a file worth copying beside the ones of a film: one the library never had, that
// no search copied before, and that its name does not give away as a bad picture. Nobody reads the
// names of these files, so the automatic choice has to.
func (s *Service) isAnother(ctx context.Context, q Query, file FileID, caption string) bool {
	had := slices.ContainsFunc(q.Held, func(h FileID) bool {
		return file.Doc == h.Doc || (file.Name != "" && file.Name == h.Name && file.Size == h.Size)
	})
	if had || indexqual.IsCAM(file.Name, caption) || indexqual.IsForeignHardSub(file.Name, caption) || s.refused(ctx, file.Doc) {
		return false
	}
	if _, copiedBefore := s.copyOf(ctx, file.Doc); copiedBefore {
		return false
	}
	held, err := s.Shelf.HoldsFile(ctx, file.Doc, file.Name, file.Size)
	s.warn("check the library for a file", err)
	return err == nil && !held
}
