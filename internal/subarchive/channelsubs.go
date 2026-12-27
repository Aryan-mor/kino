package subarchive

import (
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// ChannelSubs finds subtitle files the user posted to the channel. A file belongs to a video when
// it replies to that video, or when its name parses to the same title and episode.
type ChannelSubs struct {
	Catalog  *catalog.Catalog
	Channel  Channel
	Language string
}

// Lookup returns a subtitle for a video in the configured language, or nil.
func (c *ChannelSubs) Lookup(ctx context.Context, m subtitles.Meta) (*subtitles.SubFile, error) {
	all, err := c.Catalog.Attachments(ctx)
	if err != nil {
		return nil, err
	}
	var video *media.File
	if f, err := c.Catalog.Get(ctx, m.MessageID); err == nil {
		video = &f
	}
	var translated *subtitles.SubFile
	for _, a := range all {
		if IsArchiveName(a.FileName) || a.DocID == 0 || !Belongs(a, m.MessageID, video) {
			continue
		}
		data, err := c.Channel.Download(ctx, a.MessageID, a.DocID, a.Size)
		if err != nil {
			return nil, err
		}
		files := c.files(a, data)
		if m.Episode > 0 {
			files = subtitles.ForEpisode(files, m.Season, m.Episode)
		}
		machine, _ := subtitles.ParseShared(a.FileName)
		for _, f := range files {
			if !lang.IsLanguage(c.Language, f.Text) {
				continue
			}
			picked := f
			picked.Machine = machine
			if !machine {
				return &picked, nil
			}
			translated = &picked // used when there is no subtitle somebody made
		}
	}
	return translated, nil
}

func (c *ChannelSubs) files(a media.Attachment, data []byte) []subtitles.SubFile {
	if strings.EqualFold(path.Ext(a.FileName), ".zip") {
		files, err := subtitles.ExtractSubs(data, c.Language)
		if err != nil {
			return nil
		}
		return files
	}
	return []subtitles.SubFile{subtitles.DecodeFile(a.FileName, data, c.Language)}
}

// Belongs reports that a subtitle file in the channel is for this video: it replies to it, or its
// name parses to the same title and episode. The archive of a whole season belongs to each of its
// episodes. video may be nil, and then only a reply counts.
func Belongs(a media.Attachment, messageID int, video *media.File) bool {
	if a.ReplyTo != 0 {
		return a.ReplyTo == messageID
	}
	if video == nil {
		return false
	}
	// The caption may carry a translated title, while a subtitle is named after the file.
	for _, caption := range []string{video.Caption, ""} {
		want := naming.Parse(video.FileName, caption)
		if sameVideo(want, naming.Parse(a.FileName, "")) || want.Episode && inSeasonPack(want, a.FileName) {
			return true
		}
	}
	return false
}

func sameVideo(want, got naming.Parsed) bool {
	return sameTitle(want, got) && want.Episode == got.Episode && want.Season == got.Season && want.Number == got.Number
}

// sameTitle tells a remake from the first film by its year. Sources often differ by one year.
func sameTitle(want, got naming.Parsed) bool {
	apart := want.Year - got.Year
	return want.Title != "" && strings.EqualFold(want.Title, got.Title) &&
		(want.Year == 0 || got.Year == 0 || (apart >= -1 && apart <= 1))
}

var reSeasonPack = regexp.MustCompile(`(?i)^(.+?)[ ._-]+(?:s|season[ ._-]?)(\d{1,2})(?:[ ._-].*)?\.zip$`)

func inSeasonPack(want naming.Parsed, name string) bool {
	m := reSeasonPack.FindStringSubmatch(name)
	if m == nil {
		return false
	}
	season, err := strconv.Atoi(m[2])
	return err == nil && season == want.Season && sameTitle(want, naming.Parse(m[1]+".mkv", ""))
}
