// Package subindex shares subtitles between installations. Each one posts its subtitles to a public
// channel of its own and hands the links to the hashtag index, where the others look them up.
package subindex

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Key names a subtitle of one video in one language. Its hashtag is all the index keeps about it.
type Key struct {
	TMDB     int
	Season   int // zero for a film, and for a special
	Episode  int // zero for a film
	Language string
	// Machine is a machine translation.
	Machine bool
	// Size is the size of the video in bytes. It tells the same file from another cut of the title.
	// shortcut: two releases of one size would be taken for one file; use a hash of the video then.
	Size int64
}

var (
	// The prefix keeps these posts out of a search for videos, which asks for #tm_ tags.
	reTag      = regexp.MustCompile(`#sub_tm_(?:m_(\d+)|tv_(\d+)_(\d+)_(\d+))_([a-z]{2,3})(_mt)?_s(\d+)\b`)
	reLanguage = regexp.MustCompile(`^[a-z]{2,3}$`)
)

// Prefix is what every subtitle of the title in the language starts with, by a person or a machine.
// It is empty when the title or the episode is not known.
func (k Key) Prefix() string {
	if k.TMDB <= 0 || !reLanguage.MatchString(k.Language) || (k.Season > 0 && k.Episode <= 0) {
		return ""
	}
	if k.Episode > 0 {
		return fmt.Sprintf("#sub_tm_tv_%d_%d_%d_%s", k.TMDB, k.Season, k.Episode, k.Language)
	}
	return fmt.Sprintf("#sub_tm_m_%d_%s", k.TMDB, k.Language)
}

// Pattern is what to subscribe to at the index to hear of the subtitle, by a person or a machine. A
// series has one for all its episodes, which would use up the subscriptions one by one. It is empty when
// Prefix is.
func (k Key) Pattern() string {
	prefix := k.Prefix()
	if prefix == "" {
		return ""
	}
	if k.Episode > 0 {
		return fmt.Sprintf("#sub_tm_tv_%d_*_%s_*", k.TMDB, k.Language)
	}
	return prefix + "_*"
}

// Tag is the hashtag of the post, or empty when Prefix is.
func (k Key) Tag() string {
	tag := k.Prefix()
	if tag == "" {
		return ""
	}
	if k.Machine {
		tag += "_mt"
	}
	return tag + "_s" + strconv.FormatInt(max(k.Size, 0), 10)
}

// ParseTag reads the first subtitle hashtag in a text.
func ParseTag(text string) (Key, bool) {
	m := reTag.FindStringSubmatch(strings.ToLower(text))
	if m == nil {
		return Key{}, false
	}
	number := func(s string) int { n, _ := strconv.Atoi(s); return n }
	size, _ := strconv.ParseInt(m[7], 10, 64)
	return Key{
		TMDB: number(m[1]) + number(m[2]), Season: number(m[3]), Episode: number(m[4]),
		Language: m[5], Machine: m[6] != "", Size: size,
	}, true
}
