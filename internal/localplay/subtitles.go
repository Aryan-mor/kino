package localplay

import (
	"context"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/localmedia"
	"github.com/Aryan-mor/kino/internal/media"
)

// maxSubtitle leaves room for the fonts some styled subtitles carry.
const maxSubtitle = 16 << 20

var subtitleExt = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true}

// Subtitles reads the subtitle files beside a video: film.srt or film.fa.srt for film.mkv. A video
// that is not in one of the folders has none.
func (s *Service) Subtitles(ctx context.Context, f media.File) ([]extsubs.Sidecar, error) {
	if f.Backend != Name {
		return nil, nil
	}
	names, err := s.Files.Beside(f.Key)
	if err != nil {
		return nil, err
	}
	dir, video := path.Split(f.Key)
	slices.Sort(names)
	var out []extsubs.Sidecar
	for _, name := range names {
		if !subtitleExt[strings.ToLower(path.Ext(name))] || !strings.EqualFold(videoOf(name, names), stem(video)) {
			continue
		}
		data, err := s.readSmall(ctx, dir+name)
		if err != nil {
			s.Log.Warn("cannot read a subtitle beside a video", "message", f.MessageID, "err", err)
			continue
		}
		out = append(out, extsubs.Sidecar{Name: name[len(stem(video)):], Data: data})
	}
	return out, nil
}

// videoOf returns the name, without its extension, of the video a subtitle is for. Of film.mkv and
// film.2.mkv, film.2.fa.srt belongs to the second.
func videoOf(subtitle string, names []string) string {
	best := ""
	for _, name := range names {
		if localmedia.IsVideo(name) && len(stem(name)) > len(best) && isNamedAfter(subtitle, stem(name)) {
			best = stem(name)
		}
	}
	return best
}

func isNamedAfter(subtitle, video string) bool {
	return len(subtitle) > len(video) && strings.EqualFold(subtitle[:len(video)], video) && subtitle[len(video)] == '.'
}

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

func (s *Service) readSmall(ctx context.Context, key string) ([]byte, error) {
	r, err := s.Files.Open(ctx, key, 0, maxSubtitle)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
