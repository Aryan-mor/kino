package extsubs

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

const srt = "1\r\n00:00:01,500 --> 00:00:03,000\r\nHello <i>there</i>\r\nfriend\r\n\r\n2\r\n01:00:00,000 --> 01:00:01,000\r\nBye\r\n"

const ass = `[Script Info]
[V4+ Styles]
Format: Name, Start, End
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.50,0:00:03.00,Default,,0,0,0,,{\an8}Hello, there\Nfriend
`

func TestConvert(t *testing.T) {
	vtt, err := Convert(srt, "srt", "vtt", 0)
	if err != nil || !strings.HasPrefix(vtt, "WEBVTT\n\n00:00:01.500 --> 00:00:03.000\nHello <i>there</i>\nfriend\n") {
		t.Fatalf("vtt = %q, %v", vtt, err)
	}
	back, err := Convert(vtt, "vtt", "srt", 0)
	if err != nil || !strings.Contains(back, "2\n01:00:00,000 --> 01:00:01,000\nBye\n") {
		t.Fatalf("srt = %q, %v", back, err)
	}
	plain, err := Convert(ass, "ass", "srt", 0)
	if err != nil || plain != "1\n00:00:01,500 --> 00:00:03,000\nHello, there\nfriend\n\n" {
		t.Fatalf("from ass = %q, %v", plain, err)
	}
	if same, _ := Convert(ass, "ass", "ass", 0); same != ass {
		t.Error("ass styling was lost")
	}
	js, err := Convert(srt, "srt", "json", 0)
	if err != nil || !strings.Contains(js, `"StartPositionTicks":15000000`) {
		t.Fatalf("json = %q, %v", js, err)
	}
	moved, err := Convert(srt, "srt", "srt", time.Hour)
	if err != nil || moved != "1\n00:00:00,000 --> 00:00:01,000\nBye\n\n" {
		t.Fatalf("moved = %q, %v", moved, err)
	}
	if _, err := Convert(srt, "srt", "ass", 0); !errors.Is(err, ErrFormat) {
		t.Errorf("srt to ass gave %v", err)
	}
}

type fakeChannel struct {
	list  []media.Attachment
	data  map[int][]byte
	calls atomic.Int32
}

func (c *fakeChannel) Attachments(context.Context) ([]media.Attachment, error) { return c.list, nil }

func (c *fakeChannel) Download(_ context.Context, id int, _, _ int64) ([]byte, error) {
	c.calls.Add(1)
	data, ok := c.data[id]
	if !ok {
		return nil, errors.New("gone")
	}
	return data, nil
}

func TestListGathersEverySource(t *testing.T) {
	archive, err := subarchive.Build([]subarchive.Entry{
		{Position: 2, Ext: "srt", Language: "eng", Data: []byte(srt)},
		{Position: 3, Ext: "sup", Language: "ger", Data: []byte{1, 2}},
		{Position: 4, Ext: "ass", Language: "ger", Data: []byte{0}}, // a track without lines
		{Position: 5, Ext: "ass", Language: "ger", Data: []byte("[Events]\n0,0,Default,,0,0,0,,Hi\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{
		list: []media.Attachment{
			{MessageID: 19, DocID: 119, FileName: subarchive.Name(10, 77)}, // replaced by the next one
			{MessageID: 20, DocID: 120, FileName: subarchive.Name(10, 77)},
			{MessageID: 21, DocID: 121, FileName: "../../evil.fa.srt", ReplyTo: 10},
			{MessageID: 22, DocID: 122, FileName: "other.srt", ReplyTo: 11},
			{MessageID: 23, DocID: 123, FileName: "broken.srt", ReplyTo: 10},
		},
		data: map[int][]byte{20: archive, 21: []byte(srt), 22: []byte(srt)},
	}
	s := &Store{Dir: t.TempDir(), Catalog: channel, Channel: channel, Languages: []string{"fa"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	f := media.File{MessageID: 10, DocID: 77, FileName: "Film.2020.mkv"}
	if err := s.SaveResolved(f, "fa", ".srt", srt, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveProbe(f, subtitles.Inspection{Tracks: []subtitles.Track{{Kind: "subtitle", Index: 2, Title: "SDH"}}}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tracks, err := s.List(context.Background(), f)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, tr := range tracks {
			got = append(got, tr.Language+"/"+tr.Format)
			if text, err := s.Read(tr); err != nil || text != srt {
				t.Errorf("Read(%+v) = %q, %v", tr, text, err)
			}
		}
		if strings.Join(got, " ") != "fa/srt en/srt fa/srt" {
			t.Fatalf("tracks = %v", got)
		}
		if tracks[1].Title != "SDH (from the video)" {
			t.Errorf("archived track is called %q", tracks[1].Title)
		}
	}
	// Two good files are read once. The broken one is tried on both calls.
	if n := channel.calls.Load(); n != 4 {
		t.Errorf("%d downloads", n)
	}
}

func TestOneSubtitleIsKeptForEachLanguage(t *testing.T) {
	s := &Store{Dir: t.TempDir(), Languages: []string{"en", "fa"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	f := media.File{DocID: 7, ChannelID: 1}
	// This is how a version with one language kept it.
	if err := writeTracks(s.folder(f), resolvedFile, []Track{{Language: "fa", Format: "srt", File: "resolved.srt"}}, []string{"old"}); err != nil {
		t.Fatal(err)
	}
	for _, one := range [][2]string{{"en", "english"}, {"fa", "new"}} {
		if err := s.SaveResolved(f, one[0], "srt", one[1], false); err != nil {
			t.Fatal(err)
		}
	}
	s.Beside = func(context.Context, media.File) ([]Sidecar, error) {
		return []Sidecar{{Name: ".fa.forced.srt", Data: []byte(srt)}, {Name: ".srt", Data: []byte(srt)}, {Name: ".en.srt"}}, errors.New("one could not be read")
	}
	tracks, err := s.List(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tr := range tracks {
		text, err := s.Read(tr)
		if err != nil {
			t.Fatal(err)
		}
		if text == srt {
			text = "beside"
		}
		got = append(got, strings.Join([]string{tr.Language, tr.Title, text}, "/"))
	}
	if want := "fa/fa.forced/beside //beside fa//new en//english"; strings.Join(got, " ") != want || !tracks[0].Forced {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLanguageInAFileName(t *testing.T) {
	for stem, want := range map[string]string{
		"Film.fa": "fa", "Film.fas.forced": "fa", "Film.en.hi": "en", "Film.en.sdh": "en", "Film.hi": "hi", "Film.pt-BR": "pt",
		".de": "de", "": "", "Film": "", "fa": "", "Film.dts": "", "Film.WEB-DL": "", "Film.1080p": "",
	} {
		if got := tagged(stem); got != want {
			t.Errorf("tagged(%q) = %q, want %q", stem, got, want)
		}
	}
}

// Windows-1256 is what older Persian files are in. English comes first here, and must not win.
func TestAnOldEncodingIsReadInTheRightLanguage(t *testing.T) {
	const line = "1\n00:00:01,000 --> 00:00:03,000\nسلام، حال شما چطور است؟ امروز هوا خیلی خوب است و ما به خانه می رویم\n"
	old, err := charmap.Windows1256.NewEncoder().String(strings.ReplaceAll(line, "ی", "ي"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{Languages: []string{"en", "fa"}}
	for _, name := range []string{".fa.srt", ".srt"} {
		if text, code := s.decode(name, []byte(old)); code != "fa" || !strings.Contains(text, "سلام") {
			t.Errorf("%s: %q in %q", name, text, code)
		}
	}
}

func TestASeasonPackGivesOneEpisode(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"S01/Lost.S01E01.en.srt", "S01/Lost.S01E02.en.srt", "readme.srt"} {
		part, err := w.Create(name)
		if err == nil {
			_, err = part.Write([]byte(srt))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{list: []media.Attachment{{MessageID: 30, DocID: 130, FileName: "Lost.S01.zip"}}, data: map[int][]byte{30: buf.Bytes()}}
	s := &Store{Dir: t.TempDir(), Catalog: channel, Channel: channel, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	tracks, err := s.List(t.Context(), media.File{MessageID: 10, DocID: 77, FileName: "Lost.S01E02.1080p.mkv"})
	if err != nil || len(tracks) != 1 || tracks[0].Title != "Lost.S01E02.en" {
		t.Errorf("%+v, %v", tracks, err)
	}
}

func TestProbeIsKeptPerDocument(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	f := media.File{DocID: 5}
	if _, ok := s.Probe(f); ok {
		t.Fatal("nothing was saved yet")
	}
	if err := s.SaveProbe(f, subtitles.Inspection{Seconds: 60, Tracks: []subtitles.Track{{Kind: "audio", Index: 1}}}); err != nil {
		t.Fatal(err)
	}
	if info, ok := s.Probe(f); !ok || info.Seconds != 60 || len(info.Tracks) != 1 {
		t.Fatalf("%+v, %v", info, ok)
	}
	if _, ok := s.Probe(media.File{DocID: 6}); ok {
		t.Fatal("another document has no probe")
	}
}

func TestASharedSubtitleIsListedOnceAndKeepsItsLabel(t *testing.T) {
	name := subtitles.SharedSubtitle{Title: "Film", Language: "fa", Format: "srt", Machine: true}.Name()
	// Two installations posted the same.
	channel := &fakeChannel{
		list: []media.Attachment{
			{MessageID: 20, DocID: 120, FileName: name, ReplyTo: 10},
			{MessageID: 21, DocID: 121, FileName: name, ReplyTo: 10},
		},
		data: map[int][]byte{20: []byte(srt), 21: []byte(srt)},
	}
	f := media.File{MessageID: 10, DocID: 77, FileName: "Film.2020.mkv"}
	// The second store is of the installation that made the translation, so it has it on disk already.
	for _, made := range []bool{false, true} {
		s := &Store{Dir: t.TempDir(), Catalog: channel, Channel: channel, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		if made {
			if err := s.SaveResolved(f, "fa", "srt", srt, true); err != nil {
				t.Fatal(err)
			}
		}
		tracks, err := s.List(t.Context(), f)
		if err != nil || len(tracks) != 1 || tracks[0].Language != "fa" || tracks[0].Title != "Machine translation" {
			t.Fatalf("made here %v: tracks %+v, %v", made, tracks, err)
		}
	}
}
