package tgsearch

import (
	"context"
	"errors"
	"testing"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/tguser"
)

type pickTelegram struct {
	Telegram
	tagged []tguser.SearchHit
}

func (p pickTelegram) SearchHashtag(context.Context, string) ([]tguser.SearchHit, error) {
	return p.tagged, nil
}

func TestFindListsEveryCopiableFileOnce(t *testing.T) {
	hit := func(channel int64, message int, name string, size int64) tguser.SearchHit {
		return tguser.SearchHit{ChannelID: channel, MessageID: message, Name: name, Size: size, Caption: "#tm_m_7"}
	}
	closed := hit(5, 1, "closed.mkv", 30)
	closed.NoForward = true
	other := hit(5, 2, "other.mkv", 40)
	other.Caption = "#tm_m_8"
	s := &Service{LibraryChannel: 9, TG: pickTelegram{tagged: []tguser.SearchHit{
		hit(1, 1, "a.mkv", 10), hit(2, 1, "a.mkv", 10), hit(3, 1, "b.mkv", 20), hit(9, 1, "mine.mkv", 50), closed, other,
	}}}

	got, err := s.Find(context.Background(), Query{TMDB: 7, Movie: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "a.mkv" || got[1].Name != "b.mkv" {
		t.Fatalf("got %+v", got)
	}
}

// pickChannels answers per channel. A channel without an entry cannot be read.
type pickChannels struct {
	pickTelegram
	posts map[int64][]tguser.SearchHit
}

func (p pickChannels) SearchChannel(_ context.Context, ref tguser.SourceRef, _ string, _ int) ([]tguser.SearchHit, error) {
	hits, ok := p.posts[ref.ChannelID]
	if !ok {
		return nil, errors.New("private channel")
	}
	return hits, nil
}

func (p pickChannels) SearchPosts(context.Context, tguser.SourceRef, string, int) ([]tguser.TextPost, error) {
	return nil, nil
}

type pickSources []catalog.Source

func (p pickSources) Sources(context.Context) ([]catalog.Source, error) {
	return append([]catalog.Source(nil), p...), nil
}

func (p pickSources) NewsChannels(context.Context) ([]catalog.Source, error) { return nil, nil }

type pickTrust struct {
	Store
	denied string
}

func (p pickTrust) AllTrust(context.Context, string) (map[string]catalog.Trust, error) {
	return map[string]catalog.Trust{p.denied: {Denied: true}}, nil
}

func TestFindAsksTheDirectChannels(t *testing.T) {
	film := func(channel int64) []tguser.SearchHit {
		return []tguser.SearchHit{{ChannelID: channel, MessageID: 1, Name: "The.Matrix.1999.1080p.mkv", Size: channel}}
	}
	query := Query{TMDB: 603, Movie: true, Title: "The Matrix", Year: 1999}
	find := func(posts map[int64][]tguser.SearchHit) []tguser.SearchHit {
		t.Helper()
		s := &Service{
			TG: pickChannels{posts: posts},
			Lists: pickSources{
				{ChannelID: 1, Enabled: true}, {ChannelID: 2, Enabled: true}, {ChannelID: 3, Enabled: true},
			},
			Store: pickTrust{denied: channelKey(3)},
		}
		got, err := s.Find(context.Background(), query)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	if got := find(map[int64][]tguser.SearchHit{2: nil}); len(got) != 0 {
		t.Fatalf("nothing is there, got %+v", got)
	}
	if got := find(map[int64][]tguser.SearchHit{2: film(2), 3: film(3)}); len(got) != 1 || got[0].ChannelID != 2 {
		t.Fatalf("want the file of the open channel only, got %+v", got)
	}
}
