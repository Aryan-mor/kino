package subtitles

import (
	"context"
	"testing"
)

func TestSharedNames(t *testing.T) {
	for _, c := range []struct {
		sub  SharedSubtitle
		want string
	}{
		{SharedSubtitle{Title: "Heat", Quality: "1080p", Language: "fa", Format: "srt"}, "Heat 1080p.kino-shared.fa.srt"},
		{
			SharedSubtitle{Title: "What If...? / Extra", Season: 1, Episode: 2, Language: "de", Format: "ass", Machine: true},
			"What If... Extra S01E02.kino-shared.machine-translated.de.ass",
		},
		{SharedSubtitle{Language: "en", Format: "srt"}, "subtitle.kino-shared.en.srt"},
		{SharedSubtitle{Title: "Show", Episode: 3, Language: "de", Format: "srt"}, "Show S00E03.kino-shared.de.srt"},
	} {
		got := c.sub.Name()
		if got != c.want {
			t.Errorf("name %q, want %q", got, c.want)
		}
		if machine, ok := ParseShared(got); !ok || machine != c.sub.Machine {
			t.Errorf("%q: machine %v, ok %v", got, machine, ok)
		}
	}
	for _, name := range []string{"Heat.fa.srt", "Heat.Kino.de.srt", "jftg-subs-1-2.zip"} {
		if _, ok := ParseShared(name); ok {
			t.Errorf("%q is not one Kino posted", name)
		}
	}
}

type oneHit struct{ name string }

func (o oneHit) Search(context.Context, string) ([]RemoteHit, error) {
	return []RemoteHit{{Name: o.name, Caption: "#tm_m_5_none_de 1080p"}}, nil
}

func (oneHit) Next(context.Context, int64, int64, int) (RemoteHit, bool, error) {
	return RemoteHit{}, false, nil
}

func (o oneHit) Download(context.Context, int64, int64, int) (string, []byte, error) {
	return o.name, []byte("1\n00:00:01,000 --> 00:00:02,000\nHallo\n"), nil
}

// A machine translation of another library is not passed on as a subtitle somebody made.
func TestFindRemoteLeavesOutSharedMachineTranslations(t *testing.T) {
	q := RemoteQuery{TMDB: 5, Lang: "de", Quality: "1080p"}
	sub := SharedSubtitle{Title: "Film", Quality: "1080p", Language: "de", Format: "srt"}
	if got, err := FindRemote(t.Context(), oneHit{sub.Name()}, q); err != nil || got == nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	sub.Machine = true
	if got, err := FindRemote(t.Context(), oneHit{sub.Name()}, q); err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}
