// Package extsubs keeps the subtitles a player can load beside a video: files posted in the
// channel, the archives of embedded tracks, and subtitles found online. Everything is kept on disk,
// so a subtitle is fetched from Telegram once.
package extsubs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

const (
	// downloadTimeout bounds how long a player waits for a subtitle that is not on disk yet.
	downloadTimeout = 20 * time.Second
	// maxAttachment is the largest channel file read for its subtitles. Archives with picture
	// subtitles can be bigger, and those cannot be served as text anyway.
	maxAttachment = 32 << 20

	probeFile    = "probe.json"
	chaptersFile = "chapters.json"
	resolvedFile = "resolved.json"
	indexFile    = "index.json"

	// machineTitle names a machine translation in a player.
	machineTitle = "Machine translation"
)

// Attachments lists the subtitle files of the channel.
type Attachments interface {
	Attachments(ctx context.Context) ([]media.Attachment, error)
}

// Downloader reads one small file from the channel.
type Downloader interface {
	Download(ctx context.Context, messageID int, docID, size int64) ([]byte, error)
}

// Track is one subtitle of a video.
type Track struct {
	Language string `json:"language,omitempty"` // normalized code, empty when unknown
	Title    string `json:"title,omitempty"`
	Format   string `json:"format"` // see Format
	File     string `json:"file"`   // name inside its folder
	// Forced is a track with only the lines that are in a foreign language in the film itself.
	Forced bool `json:"forced,omitempty"`
	dir    string
	text   string // set for a file that is not in the store
}

// Sidecar is a subtitle file beside a video on this computer.
type Sidecar struct {
	// Name is what follows the name of the video, such as ".fa.forced.srt".
	Name string
	Data []byte
}

// Store finds and keeps subtitles below Dir.
type Store struct {
	Dir     string
	Catalog Attachments
	Channel Downloader
	// ChannelID is the channel both of them read. A video of another channel has no files there, but
	// can have the message id one of them replies to.
	ChannelID int64
	// Beside reads the subtitle files beside a video on this computer. Nil means there are none.
	Beside func(ctx context.Context, f media.File) ([]Sidecar, error)
	// Languages are the user's languages, the preferred one first. They decide how a file that is not
	// Unicode is decoded.
	Languages []string
	Log       *slog.Logger

	flight singleflight.Group
}

// List returns the subtitles of a video in a stable order: the files beside it, the resolved ones,
// then channel files from oldest to newest. A file that cannot be read is left out and tried again
// next time.
func (s *Store) List(ctx context.Context, f media.File) ([]Track, error) {
	resolved, err := readTracks(s.folder(f), resolvedFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := append(s.beside(ctx, f), resolved...)
	if f.ChannelID != s.ChannelID {
		return out, nil
	}
	all, err := s.Catalog.Attachments(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range s.owned(all, f) {
		tracks, err := s.attachment(ctx, f, a)
		if _, shared := subtitles.ParseShared(a.FileName); shared {
			// Kino posted this one. Who posted it has the text on disk already, and two installations may post
			// the same.
			tracks = slices.DeleteFunc(tracks, func(t Track) bool { return listed(out, t) })
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.Log.Warn("cannot read a subtitle from the channel", "message", a.MessageID, "err", err)
			continue
		}
		out = append(out, tracks...)
	}
	return out, nil
}

func listed(tracks []Track, one Track) bool {
	return slices.ContainsFunc(tracks, func(t Track) bool { return t.Language == one.Language && t.Title == one.Title })
}

func (s *Store) beside(ctx context.Context, f media.File) []Track {
	if s.Beside == nil {
		return nil
	}
	files, err := s.Beside(ctx, f)
	if err != nil {
		s.Log.Warn("cannot read the subtitles beside a video", "message", f.MessageID, "err", err)
	}
	var out []Track
	for _, one := range files {
		ext := path.Ext(one.Name)
		label := strings.TrimSuffix(one.Name, ext)
		text, language := s.decode(one.Name, one.Data)
		format := Format(ext)
		if format == "" || strings.TrimSpace(text) == "" {
			continue
		}
		title := strings.Trim(label, ".")
		if languageCode(title) == language {
			title = ""
		}
		out = append(out, Track{Language: language, Title: title, Format: format, Forced: forced(label), text: text})
	}
	return out
}

// Read returns the text of a track in its own format.
func (s *Store) Read(t Track) (string, error) {
	if t.dir == "" {
		return t.text, nil
	}
	raw, err := os.ReadFile(filepath.Join(t.dir, t.File))
	return string(raw), err
}

// SaveResolved keeps the subtitle the resolver chose for a video, replacing an earlier one in the
// same language. machine marks a machine translation.
func (s *Store) SaveResolved(f media.File, language, format, text string, machine bool) error {
	kind := Format(format)
	if kind == "" {
		return ErrFormat
	}
	dir := s.folder(f)
	tracks, err := readTracks(dir, resolvedFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	track := Track{Language: language, Format: kind, File: "resolved." + language + "." + kind}
	if machine {
		track.Title = machineTitle
	}
	if at := slices.IndexFunc(tracks, func(t Track) bool { return t.Language == language }); at >= 0 {
		tracks[at] = track
	} else {
		tracks = append(tracks, track)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, track.File), []byte(text), 0o600); err != nil {
		return err
	}
	return writeJSONFile(dir, resolvedFile, tracks)
}

// SaveProbe keeps the audio and subtitle tracks found inside a video.
func (s *Store) SaveProbe(f media.File, info subtitles.Inspection) error {
	return writeJSONFile(s.folder(f), probeFile, info)
}

// Probe returns what SaveProbe kept. ok is false for a video that was never inspected.
func (s *Store) Probe(f media.File) (info subtitles.Inspection, ok bool) {
	raw, err := os.ReadFile(filepath.Join(s.folder(f), probeFile))
	if err != nil {
		return info, false
	}
	return info, json.Unmarshal(raw, &info) == nil
}

// SaveChapters keeps the chapters of a video, also when it has none, so they are read once.
func (s *Store) SaveChapters(f media.File, chapters []subtitles.Chapter) error {
	return writeJSONFile(s.folder(f), chaptersFile, chapters)
}

// Chapters returns what SaveChapters kept. ok is false for a video whose chapters were never read.
func (s *Store) Chapters(f media.File) (chapters []subtitles.Chapter, ok bool) {
	raw, err := os.ReadFile(filepath.Join(s.folder(f), chaptersFile))
	if err != nil {
		return nil, false
	}
	return chapters, json.Unmarshal(raw, &chapters) == nil
}

// folder is keyed by the document, so a replaced video never shows the subtitles of the old one.
func (s *Store) folder(f media.File) string {
	return filepath.Join(s.Dir, strconv.FormatInt(f.DocID, 10))
}

// owned picks the channel files of a video. A newer archive takes the place of an older one.
func (s *Store) owned(all []media.Attachment, f media.File) []media.Attachment {
	var out []media.Attachment
	archive := -1
	for _, a := range all {
		if a.DocID == 0 || a.Size > maxAttachment || !s.owns(a, f) {
			continue
		}
		if subarchive.IsArchiveName(a.FileName) {
			if archive >= 0 {
				out[archive] = a
				continue
			}
			archive = len(out)
		}
		out = append(out, a)
	}
	return out
}

func (s *Store) owns(a media.Attachment, f media.File) bool {
	if subarchive.IsArchiveName(a.FileName) {
		_, doc, ok := subarchive.ParseName(a.FileName)
		return ok && doc == f.DocID
	}
	return subarchive.Belongs(a, f.MessageID, &f)
}

func (s *Store) attachment(ctx context.Context, f media.File, a media.Attachment) ([]Track, error) {
	dir := filepath.Join(s.folder(f), "a"+strconv.FormatInt(a.DocID, 10))
	tracks, err := readTracks(dir, indexFile)
	if err == nil {
		return tracks, nil
	}
	// The download goes on when the player that asked gives up, so the next request finds it.
	done := s.flight.DoChan(dir, func() (any, error) {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), downloadTimeout)
		defer cancel()
		data, err := s.Channel.Download(dctx, a.MessageID, a.DocID, a.Size)
		if err != nil {
			return nil, err
		}
		tracks, texts, err := s.unpack(f, a, data)
		if err != nil {
			return nil, err
		}
		return nil, writeTracks(dir, indexFile, tracks, texts)
	})
	select {
	case res := <-done:
		if res.Err != nil {
			return nil, res.Err
		}
		return readTracks(dir, indexFile)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// unpack reads the text subtitles of one channel file. Names inside it are never used as paths.
func (s *Store) unpack(f media.File, a media.Attachment, data []byte) (tracks []Track, texts []string, err error) {
	add := func(language, title, ext, text string) {
		format := Format(ext)
		if format == "" || strings.TrimSpace(text) == "" {
			return
		}
		tracks = append(tracks, Track{
			Language: language, Title: title, Format: format, File: fmt.Sprintf("%d.%s", len(tracks), format),
		})
		texts = append(texts, text)
	}
	if subarchive.IsArchiveName(a.FileName) {
		entries, err := subarchive.Read(data)
		if err != nil {
			return nil, nil, err
		}
		inside, _ := s.Probe(f)
		for _, e := range entries {
			if e.Empty() || e.Untimed() {
				continue
			}
			language := lang.Normalize(e.Language)
			add(language, embeddedTitle(inside.Tracks, e.Position, language), e.Ext, string(e.Data))
		}
		return tracks, texts, nil
	}
	files := []subtitles.SubFile{subtitles.DecodeFile(a.FileName, data, s.codes(a.FileName)...)}
	if strings.EqualFold(path.Ext(a.FileName), ".zip") {
		if files, err = subtitles.ExtractSubs(data, s.Languages...); err != nil {
			return nil, nil, err
		}
	}
	if video := naming.Parse(f.FileName, f.Caption); video.Episode {
		files = subtitles.ForEpisode(files, video.Season, video.Number)
	}
	for _, file := range files {
		stem := strings.TrimSuffix(path.Base(file.Name), path.Ext(file.Name))
		if machine, shared := subtitles.ParseShared(file.Name); shared {
			// The name is Kino's own and says nothing to a viewer, apart from the label.
			stem = ""
			if machine {
				stem = machineTitle
			}
		}
		before := len(tracks)
		add(s.languageOf(file), stem, file.Ext, file.Text)
		if len(tracks) > before {
			tracks[before].Forced = forced(stem)
		}
	}
	return tracks, texts, nil
}

// embeddedTitle names an archived track. The same track is also listed inside the video, for players
// that can show it there.
func embeddedTitle(inside []subtitles.Track, position int, language string) string {
	name := ""
	for _, t := range inside {
		if t.Index == position {
			name = t.Title
		}
	}
	if name == "" && language != "" {
		name = strings.ToUpper(lang.ISO3(language))
	}
	return strings.TrimSpace(name + " (from the video)")
}

func (s *Store) decode(name string, data []byte) (text, language string) {
	file := subtitles.DecodeFile(name, data, s.codes(name)...)
	return file.Text, s.languageOf(file)
}

// codes lists the languages to try for a file that is not Unicode, the one in its name first.
func (s *Store) codes(name string) []string {
	if code := tagged(strings.TrimSuffix(name, path.Ext(name))); code != "" {
		return append([]string{code}, s.Languages...)
	}
	return s.Languages
}

// languageOf reads a code such as the "fa" of film.fa.srt, then looks at the text itself.
func (s *Store) languageOf(file subtitles.SubFile) string {
	if code := tagged(strings.TrimSuffix(file.Name, path.Ext(file.Name))); code != "" {
		return code
	}
	for _, code := range append(slices.Clone(s.Languages), "en") {
		if lang.IsLanguage(code, file.Text) {
			return code
		}
	}
	return ""
}

// tagged reads the language code at the end of a name, before words such as "forced". It is empty
// when there is none.
func tagged(stem string) string {
	parts := strings.Split(strings.ToLower(stem), ".")
	for i := len(parts) - 1; i > 0; i-- {
		switch parts[i] {
		case "forced", "sdh", "cc", "default":
			continue
		case "hi": // hearing impaired behind a language, and otherwise Hindi
			if i > 1 && languageCode(parts[i-1]) != "" {
				continue
			}
		}
		return languageCode(parts[i])
	}
	return ""
}

// languageCode takes two letters, or three that have a short form. Many other words of three letters,
// such as "dts" and "sub", are codes of small languages too.
func languageCode(word string) string {
	if code := lang.Normalize(word); len(code) == 2 {
		return code
	}
	return ""
}

func forced(stem string) bool {
	return slices.Contains(strings.Split(strings.ToLower(stem), "."), "forced")
}

func readTracks(dir, index string) ([]Track, error) {
	raw, err := os.ReadFile(filepath.Join(dir, index))
	if err != nil {
		return nil, err
	}
	var tracks []Track
	if err := json.Unmarshal(raw, &tracks); err != nil {
		return nil, err
	}
	for i := range tracks {
		tracks[i].dir = dir
	}
	return tracks, nil
}

// writeTracks writes the index last, so a half-written folder is not taken for a finished one.
func writeTracks(dir, index string, tracks []Track, texts []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for i, t := range tracks {
		if err := os.WriteFile(filepath.Join(dir, t.File), []byte(texts[i]), 0o600); err != nil {
			return err
		}
	}
	return writeJSONFile(dir, index, tracks)
}

func writeJSONFile(dir, name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}
