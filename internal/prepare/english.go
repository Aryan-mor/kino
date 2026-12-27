package prepare

import (
	"context"
	"regexp"

	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/jellyfin"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// reNotDialogue finds tracks that say something else than the actors.
var reNotDialogue = regexp.MustCompile(`(?i)\bcommentary\b|\bforced\b|\bsigns?\s*(&|and|/|,)\s*songs?\b`)

// english returns the English dialogue that came with a video, as .srt, or an empty text. The files
// beside the video are read first, and then the tracks inside it.
func (w *Worker) english(ctx context.Context, f media.File, info subtitles.Inspection) string {
	tracks, err := w.Store.List(ctx, f)
	if err != nil {
		w.Log.Warn("cannot list the subtitles of a video", "message", f.MessageID, "err", err)
	}
	for _, t := range tracks {
		if t.Language != "en" || t.Forced || reNotDialogue.MatchString(t.Title) {
			continue
		}
		text, err := w.Store.Read(t)
		if err != nil {
			continue
		}
		if srt := dialogue(text, t.Format, info.Seconds); srt != "" {
			return srt
		}
	}
	return w.englishInside(ctx, f, info)
}

// englishInside takes the track out of the video through its index. A video without a usable index would
// have to be read whole. The subtitle archive does that later, and the next check finds the track there.
func (w *Worker) englishInside(ctx context.Context, f media.File, info subtitles.Inspection) string {
	var want []subtitles.ExtractTrack
	for _, t := range info.Tracks {
		if t.IsText() && (t.Language == "en" || t.Language == "") && !reNotDialogue.MatchString(t.Title) {
			ext := jellyfin.SubtitleStream{Codec: t.Codec}.Ext()
			want = append(want, subtitles.ExtractTrack{Position: t.Index, Codec: t.Codec, Ext: ext})
		}
	}
	if w.Open == nil || len(want) == 0 {
		return ""
	}
	file := w.Open(ctx, f)
	if file == nil {
		return ""
	}
	texts, err := subtitles.ExtractSparse(ctx, file, f.Size, want)
	if err != nil {
		w.Log.Info("cannot translate the track inside a video", "message", f.MessageID, "why", err)
		return ""
	}
	for _, t := range want {
		srt := dialogue(string(texts[t.Position]), extsubs.Format(t.Ext), info.Seconds)
		if srt != "" && lang.IsLanguage("en", srt) {
			return srt
		}
	}
	return ""
}

func dialogue(text, format string, seconds int) string {
	srt, err := extsubs.Convert(text, format, "srt", 0)
	if err != nil || !subtitles.IsDialogue(srt, seconds) {
		return ""
	}
	return srt
}
