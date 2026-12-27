package jfapi

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// mediaSource is Jellyfin's MediaSourceInfo. Kino only plays files as they are.
type mediaSource struct {
	Protocol              string            `json:"Protocol"`
	ID                    string            `json:"Id"`
	Path                  string            `json:"Path"`
	Type                  string            `json:"Type"`
	Container             string            `json:"Container"`
	Size                  int64             `json:"Size"`
	Name                  string            `json:"Name"`
	IsRemote              bool              `json:"IsRemote"`
	ETag                  string            `json:"ETag"`
	RunTimeTicks          int64             `json:"RunTimeTicks,omitempty"`
	ReadAtNativeFramerate bool              `json:"ReadAtNativeFramerate"`
	IgnoreDts             bool              `json:"IgnoreDts"`
	IgnoreIndex           bool              `json:"IgnoreIndex"`
	GenPtsInput           bool              `json:"GenPtsInput"`
	SupportsTranscoding   bool              `json:"SupportsTranscoding"`
	SupportsDirectStream  bool              `json:"SupportsDirectStream"`
	SupportsDirectPlay    bool              `json:"SupportsDirectPlay"`
	IsInfiniteStream      bool              `json:"IsInfiniteStream"`
	UseMostCompatible     bool              `json:"UseMostCompatibleTranscodingProfile"`
	RequiresOpening       bool              `json:"RequiresOpening"`
	RequiresClosing       bool              `json:"RequiresClosing"`
	RequiresLooping       bool              `json:"RequiresLooping"`
	SupportsProbing       bool              `json:"SupportsProbing"`
	VideoType             string            `json:"VideoType"`
	MediaStreams          []mediaStream     `json:"MediaStreams"`
	MediaAttachments      []struct{}        `json:"MediaAttachments"`
	Formats               []string          `json:"Formats"`
	Bitrate               int64             `json:"Bitrate,omitempty"`
	RequiredHTTPHeaders   map[string]string `json:"RequiredHttpHeaders"`
	DirectStreamURL       string            `json:"DirectStreamUrl,omitempty"`
	TranscodingURL        *string           `json:"TranscodingUrl"`
	TranscodingProtocol   string            `json:"TranscodingSubProtocol"`
	DefaultAudio          *int              `json:"DefaultAudioStreamIndex,omitempty"`
	DefaultSubtitle       *int              `json:"DefaultSubtitleStreamIndex,omitempty"`
	HasSegments           bool              `json:"HasSegments"`
}

// mediaStream is Jellyfin's MediaStream.
type mediaStream struct {
	Codec                  string `json:"Codec,omitempty"`
	Language               string `json:"Language,omitempty"`
	Title                  string `json:"Title,omitempty"`
	DisplayTitle           string `json:"DisplayTitle"`
	VideoRange             string `json:"VideoRange"`
	VideoRangeType         string `json:"VideoRangeType"`
	AudioSpatialFormat     string `json:"AudioSpatialFormat"`
	IsInterlaced           bool   `json:"IsInterlaced"`
	BitRate                int64  `json:"BitRate,omitempty"`
	Channels               int    `json:"Channels,omitempty"`
	Height                 int    `json:"Height,omitempty"`
	Width                  int    `json:"Width,omitempty"`
	IsDefault              bool   `json:"IsDefault"`
	IsForced               bool   `json:"IsForced"`
	IsHearingImpaired      bool   `json:"IsHearingImpaired"`
	Type                   string `json:"Type"`
	Index                  int    `json:"Index"`
	IsExternal             bool   `json:"IsExternal"`
	DeliveryMethod         string `json:"DeliveryMethod,omitempty"`
	DeliveryURL            string `json:"DeliveryUrl,omitempty"`
	IsExternalURL          *bool  `json:"IsExternalUrl,omitempty"`
	IsTextSubtitleStream   bool   `json:"IsTextSubtitleStream"`
	SupportsExternalStream bool   `json:"SupportsExternalStream"`
	Path                   string `json:"Path,omitempty"`

	track *extsubs.Track
}

var containerTypes = map[string]string{
	"mkv": "video/x-matroska", "mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "webm": "video/webm",
	"avi": "video/x-msvideo", "ts": "video/mp2t", "m2ts": "video/mp2t", "wmv": "video/x-ms-wmv", "flv": "video/x-flv",
	"mpg": "video/mpeg", "mpeg": "video/mpeg",
}

// newStream fills the fields that hold one of a fixed set of words. Apps with a strict decoder refuse
// an empty one.
func newStream(kind string, index int) mediaStream {
	return mediaStream{Type: kind, Index: index, VideoRange: "Unknown", VideoRangeType: "Unknown", AudioSpatialFormat: "None"}
}

// container names the file format, from the file name first and then from the MIME type.
func container(f media.File) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(f.FileName)), ".")
	if containerTypes[ext] != "" || strings.HasPrefix(f.MIME, "image/") && ext != "" {
		return ext
	}
	for _, name := range []string{"mkv", "mp4", "mov", "webm", "avi", "ts", "wmv", "flv", "mpeg"} {
		if containerTypes[name] == f.MIME {
			return name
		}
	}
	return "mkv"
}

// contentType corrects files that were sent to Telegram without a useful MIME type.
func contentType(f media.File) string {
	if strings.HasPrefix(f.MIME, "video/") || strings.HasPrefix(f.MIME, "image/") {
		return f.MIME
	}
	return containerTypes[container(f)]
}

// innerTracks lists the tracks inside a file: measured, or as its signed caption says. ok is false
// when neither knows.
func (s *Server) innerTracks(f media.File) (tracks []subtitles.Track, ok bool) {
	if info, ok := s.subs.Probe(f); ok {
		return info.Tracks, true
	}
	meta, signed := sign.ParseCaption(f.Caption)
	if !signed || len(meta.Audio) == 0 {
		return nil, false
	}
	for _, a := range meta.Audio {
		if !a.HasIndex {
			return nil, false
		}
		tracks = append(tracks, subtitles.Track{Kind: "audio", Index: a.Index, Codec: "aac", Language: lang.Normalize(a.Lang)})
	}
	for _, t := range meta.Soft {
		if !t.HasIndex {
			return nil, false
		}
		tracks = append(tracks, subtitles.Track{Kind: "subtitle", Index: t.Index, Codec: t.Codec, Language: lang.Normalize(t.Lang)})
	}
	return tracks, true
}

// guessCodec reads the release tokens of a file name.
func guessCodec(name string, tokens [][2]string, fallback string) string {
	name = strings.ToLower(name)
	for _, t := range tokens {
		if strings.Contains(name, t[0]) {
			return t[1]
		}
	}
	return fallback
}

var (
	videoTokens = [][2]string{{"x265", "hevc"}, {"h265", "hevc"}, {"h.265", "hevc"}, {"hevc", "hevc"}, {"av1", "av1"}, {"vp9", "vp9"}, {"xvid", "mpeg4"}}
	audioTokens = [][2]string{{"ddp", "eac3"}, {"eac3", "eac3"}, {"dd+", "eac3"}, {"truehd", "truehd"}, {"dts", "dts"}, {"ac3", "ac3"}, {"dd5", "ac3"}, {"opus", "opus"}, {"flac", "flac"}}
)

// embedded describes the picture, the sound and the subtitles inside a file. Without a probe it
// assumes one picture and one sound track.
func (s *Server) embedded(f media.File) []mediaStream {
	video := newStream("Video", 0)
	video.Codec, video.IsDefault = guessCodec(f.FileName, videoTokens, "h264"), true
	video.Width, video.Height = f.Width, f.Height
	video.DisplayTitle = strings.TrimSpace(firstOf(subtitles.FileQuality(f.FileName, f.Caption), "") + " " + strings.ToUpper(video.Codec))
	audioCodec := guessCodec(f.FileName, audioTokens, "aac")
	tracks, known := s.innerTracks(f)
	if !known {
		tracks = []subtitles.Track{{Kind: "audio", Index: 1, Codec: audioCodec}}
	}
	// The picture is normally first. When another track holds number 0, it takes the free one.
	taken := map[int]bool{}
	for _, t := range tracks {
		taken[t.Index] = true
	}
	for taken[video.Index] {
		video.Index++
	}
	out := []mediaStream{video}
	firstAudio := true
	for _, t := range tracks {
		m := newStream("Subtitle", t.Index)
		m.Codec, m.Language, m.Title = t.Codec, iso3(t.Language), t.Title
		if t.Kind == "audio" {
			m.Type, m.IsDefault = "Audio", firstAudio
			m.DisplayTitle = trackTitle(t.Language, t.Title, t.Codec)
			firstAudio = false
		} else {
			m.DeliveryMethod = "Embed"
			m.Codec, m.IsTextSubtitleStream = subtitleCodec(t.Codec)
			m.DisplayTitle = trackTitle(t.Language, t.Title, m.Codec)
		}
		out = append(out, m)
	}
	return out
}

func iso3(code string) string {
	if code == "" {
		return ""
	}
	return lang.ISO3(code)
}

func trackTitle(language, title, codec string) string {
	name := firstOf(title, strings.ToUpper(iso3(language)), "Undefined")
	return name + " - " + strings.ToUpper(codec)
}

// subtitleCodec maps ffmpeg's name of a subtitle codec to Jellyfin's, and tells text from pictures.
func subtitleCodec(codec string) (name string, text bool) {
	switch strings.ToLower(codec) {
	case "hdmv_pgs_subtitle", "pgs", "pgssub", "sup":
		return "PGSSUB", false
	case "dvd_subtitle", "vob", "dvdsub":
		return "DVDSUB", false
	case "dvb_subtitle":
		return "DVBSUB", false
	case "webvtt", "vtt":
		return "webvtt", true
	case "srt":
		return "subrip", true
	default:
		return strings.ToLower(codec), true
	}
}

// external describes the subtitles kept beside a file, numbered after the tracks inside it.
func (s *Server) external(ctx context.Context, n *node, v version, first int, token string) ([]mediaStream, error) {
	tracks, err := s.subs.List(ctx, v.File)
	if err != nil {
		return nil, err
	}
	out := make([]mediaStream, 0, len(tracks))
	for i, t := range tracks {
		codec, _ := subtitleCodec(t.Format)
		notURL := false
		m := newStream("Subtitle", first+i)
		m.Codec, m.Language, m.Title = codec, iso3(t.Language), t.Title
		m.DisplayTitle = trackTitle(t.Language, t.Title, codec) + " - External"
		m.IsForced = t.Forced
		m.IsExternal, m.IsTextSubtitleStream, m.SupportsExternalStream = true, true, true
		m.DeliveryMethod, m.IsExternalURL = "External", &notURL
		m.DeliveryURL = withToken("/Videos/"+n.ID+"/"+v.ID+"/Subtitles/"+itoa(m.Index)+"/0/Stream."+t.Format, token)
		m.Path = "/Subtitles/" + itoa(m.Index) + "." + t.Format
		m.track = &t
		out = append(out, m)
	}
	return out, nil
}

// source describes one file of an item. withExternal also lists the subtitles beside it, which may
// have to be read from Telegram first.
func (s *Server) source(ctx context.Context, n *node, v version, withExternal bool, token string) (mediaSource, error) {
	f := v.File
	streams := s.embedded(f)
	if withExternal {
		next := 0
		for _, m := range streams {
			next = max(next, m.Index+1)
		}
		more, err := s.external(ctx, n, v, next, token)
		if err != nil {
			return mediaSource{}, err
		}
		streams = append(streams, more...)
	}
	seconds := s.seconds(n, f)
	kind := container(f)
	src := mediaSource{
		Protocol: "File", ID: v.ID, Path: displayPath(f), Type: "Default", Container: kind, Size: f.Size,
		Name: firstOf(subtitles.FileQuality(f.FileName, f.Caption), f.FileName, n.Name), ETag: v.ID,
		RunTimeTicks: int64(seconds) * ticksPerSecond, SupportsDirectStream: true, SupportsDirectPlay: true,
		SupportsProbing: true, HasSegments: true, VideoType: "VideoFile", MediaStreams: streams, MediaAttachments: []struct{}{},
		Formats: []string{}, RequiredHTTPHeaders: map[string]string{}, TranscodingProtocol: "http",
		DirectStreamURL: withToken("/Videos/"+n.ID+"/stream."+kind+"?static=true&mediaSourceId="+v.ID, token),
	}
	if seconds > 0 {
		src.Bitrate = f.Size * 8 / int64(seconds)
	}
	src.DefaultAudio, src.DefaultSubtitle = s.defaultStreams(streams)
	return src, nil
}

// defaultStreams picks the first sound track, and the first subtitle in the most preferred language
// that has one. Somebody who prefers the language of the sound needs no subtitle in a later one.
func (s *Server) defaultStreams(streams []mediaStream) (audio, subtitle *int) {
	spoken := ""
	if i := slices.IndexFunc(streams, func(m mediaStream) bool { return m.Type == "Audio" }); i >= 0 {
		audio, spoken = &streams[i].Index, streams[i].Language
	}
	for _, code := range s.opts.Languages {
		want := iso3(code)
		for i, m := range streams {
			if m.Type == "Subtitle" && m.Language == want && !m.IsForced {
				return audio, &streams[i].Index
			}
		}
		if spoken == want {
			break
		}
	}
	return audio, nil
}

// sources describes every file of an item.
func (s *Server) sources(ctx context.Context, n *node, withExternal bool, token string) ([]mediaSource, error) {
	out := make([]mediaSource, 0, len(n.Files))
	for _, v := range n.Files {
		src, err := s.source(ctx, n, v, withExternal, token)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, nil
}

func withToken(address, token string) string {
	if token == "" {
		return address
	}
	separator := "?"
	if strings.Contains(address, "?") {
		separator = "&"
	}
	return address + separator + "api_key=" + token
}
