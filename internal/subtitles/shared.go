package subtitles

import (
	"fmt"
	"regexp"
	"strings"
)

// The subtitles Kino posts under a video carry these marks in their names, because the channel keeps no
// caption for a subtitle file.
const (
	sharedMark  = ".kino-shared"
	machineMark = ".machine-translated"
)

var (
	reShared = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(sharedMark) + `(` + regexp.QuoteMeta(machineMark) +
		`)?\.[a-z]{2,3}\.(?:srt|ass|ssa|vtt)$`)
	reNotInName = regexp.MustCompile(`[\x00-\x1f\\/:*?"<>|]+`)
)

// SharedSubtitle describes a subtitle Kino posts under a video.
type SharedSubtitle struct {
	Title   string
	Season  int // zero for a film, and for a special
	Episode int // zero for a film
	Quality string
	// Language is the normalized code, and Format is "srt" or "ass".
	Language string
	Format   string
	// Machine is a machine translation.
	Machine bool
}

// Name is the file name. It keeps what a search matches on: the episode and the picture size. The language
// is last, where players and Kino read it.
func (s SharedSubtitle) Name() string {
	name := strings.Join(strings.Fields(reNotInName.ReplaceAllString(s.Title, " ")), " ")
	if name == "" {
		name = "subtitle"
	}
	if s.Episode > 0 {
		name += fmt.Sprintf(" S%02dE%02d", s.Season, s.Episode)
	}
	if s.Quality != "" {
		name += " " + s.Quality
	}
	name += sharedMark
	if s.Machine {
		name += machineMark
	}
	return name + "." + s.Language + "." + s.Format
}

// ParseShared reports that a file is one Kino posted under a video, and whether it holds a machine
// translation.
func ParseShared(name string) (machine, ok bool) {
	m := reShared.FindStringSubmatch(name)
	if m == nil {
		return false, false
	}
	return m[1] != "", true
}
