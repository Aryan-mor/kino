package indexer

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"

	"golang.org/x/sync/errgroup"

	"github.com/Aryan-mor/kino/internal/autofilter"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
)

// lookupsAtOnce keeps a check of a whole library below TMDB's limit of about 40 calls a second.
const lookupsAtOnce = 4

// TitleRef names a film or series on TMDB. A film and a series can have the same number.
type TitleRef struct {
	TMDB   int  `json:"tmdb"`
	Series bool `json:"series"`
}

// ExcludedTitle is a title in the library that the country rule would keep out today.
type ExcludedTitle struct {
	TitleRef
	Name      string
	Year      int
	Countries []string
	// Partner means that a country which is allowed took part too.
	Partner bool
	Files   []media.File
}

// Excluded lists the titles in the library whose country is excluded. It leaves out what somebody
// asked for or sent by hand. unchecked counts the titles that could not be looked up.
func (x *Indexer) Excluded(ctx context.Context) (titles []ExcludedTitle, unchecked int, err error) {
	if !x.hasCountryRule() {
		return nil, 0, nil
	}
	listed, err := x.listedTitles(ctx)
	if err != nil {
		return nil, 0, err
	}
	rule := autofilter.Load(x.countryEnv)
	unwanted := make([]bool, len(listed))
	var failed atomic.Int32
	var group errgroup.Group
	group.SetLimit(lookupsAtOnce)
	for i := range listed {
		t := &listed[i]
		group.Go(func() error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			no, err := x.unwanted(ctx, t.TMDB, t.Series)
			if err != nil {
				failed.Add(1)
				x.log.Warn("cannot apply the country rule", "tmdb", t.TMDB, "err", err)
				return nil
			}
			if no {
				// The answer is remembered, so this asks nobody.
				origin, err := x.origin(ctx, t.TMDB, t.Series)
				if err != nil {
					return err
				}
				unwanted[i], t.Countries = true, origin.Countries
				t.Partner = slices.ContainsFunc(origin.Countries, func(code string) bool {
					return !rule.BlocksCountry(autofilter.Title{Countries: []string{code}})
				})
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, 0, err
	}
	for i, t := range listed {
		if unwanted[i] {
			titles = append(titles, t)
		}
	}
	return titles, int(failed.Load()), nil
}

// RemoveExcluded takes the picked titles out of the library. Each is judged again, so a title that
// was asked for since it was listed stays. The posts stay in the channel.
func (x *Indexer) RemoveExcluded(ctx context.Context, picked []TitleRef) (removed int, err error) {
	if !x.hasCountryRule() {
		return 0, nil
	}
	want := map[TitleRef]bool{}
	for _, ref := range picked {
		want[ref] = true
	}
	listed, err := x.listedTitles(ctx)
	if err != nil {
		return 0, err
	}
	for _, t := range listed {
		if !want[t.TitleRef] {
			continue
		}
		if unwanted, err := x.unwanted(ctx, t.TMDB, t.Series); err != nil {
			return removed, err
		} else if !unwanted {
			continue
		}
		if err := x.removeTitle(ctx, t); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// listedTitles groups the films and episodes in the library by title. Files a person sent by hand
// are left out.
func (x *Indexer) listedTitles(ctx context.Context) ([]ExcludedTitle, error) {
	all, err := x.cat.All(ctx)
	if err != nil {
		return nil, err
	}
	var out []ExcludedTitle
	at := map[TitleRef]int{}
	for _, f := range all {
		if f.Kept || strings.HasPrefix(f.RelPath, "Music/") || strings.HasPrefix(f.RelPath, "Home/") {
			continue
		}
		p := naming.Parse(f.FileName, f.Caption)
		if p.TMDBID <= 0 {
			continue
		}
		ref := TitleRef{TMDB: p.TMDBID, Series: p.Episode}
		i, seen := at[ref]
		if !seen {
			i = len(out)
			at[ref] = i
			out = append(out, ExcludedTitle{TitleRef: ref, Name: p.Title, Year: p.Year})
		}
		out[i].Files = append(out[i].Files, f)
	}
	return out, nil
}

func (x *Indexer) removeTitle(ctx context.Context, t ExcludedTitle) error {
	for _, f := range t.Files {
		if err := x.remove(ctx, f); err != nil {
			return err
		}
		x.log.Info("removed excluded country", "message", f.MessageID, "tmdb", t.TMDB, "file", f.FileName)
	}
	return nil
}
