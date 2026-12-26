// Package rules holds what Kino does with a file by itself. A rule names an event, the files it is
// about and one built-in action.
//
// The rules are asked, not run: a worker finds its open work in the catalog and asks here whether a
// file is to be handled. So work that a restart or a failure interrupted is picked up again, and a
// file that a rule leaves out waits until a rule wants it.
package rules

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
)

// Action is something Kino can do with a file.
type Action string

const (
	// FindSubtitle looks for a subtitle in the preferred language.
	FindSubtitle Action = "find_subtitle"
	// TranslateSubtitle translates an English subtitle when none was found.
	TranslateSubtitle Action = "translate_subtitle"
	// ExtractSubtitles keeps the subtitles inside a video in the channel.
	ExtractSubtitles Action = "extract_subtitles"
)

// builtin is an action and the event it follows.
type builtin struct {
	Action Action
	Event  events.Name
}

// actions are the built-in actions, in the order they are listed.
var actions = []builtin{
	{FindSubtitle, events.FileAdded},
	{TranslateSubtitle, events.SubtitleMissing},
	{ExtractSubtitles, events.FileAdded},
}

// The titles a rule can be about.
const (
	Movies = "movies"
	Series = "series"
)

// maxRules keeps a mistake in a script from filling the database.
const maxRules = 100

// Conditions pick the files of a rule. An empty one picks every file.
type Conditions struct {
	// Titles is Movies, Series or empty.
	Titles string `json:"titles"`
	// Qualities are picture sizes, named as in INDEX_QUALITIES. A file whose size is unknown has none.
	Qualities []string `json:"qualities"`
}

// Rule is one thing Kino does by itself.
type Rule struct {
	Event  events.Name `json:"event"`
	When   Conditions  `json:"when"`
	Action Action      `json:"action"`
	// SkipLanguages are the languages ExtractSubtitles leaves inside the video.
	SkipLanguages []string `json:"skip_languages"`
}

// Defaults is what Kino does until somebody makes rules: every action, for every file.
func Defaults() []Rule {
	out := make([]Rule, 0, len(actions))
	for _, a := range actions {
		out = append(out, Rule{Event: a.Event, Action: a.Action, When: Conditions{Qualities: []string{}}, SkipLanguages: []string{}})
	}
	return out
}

// clean checks a rule and gives its values one form. The event may be left out.
func (r Rule) clean() (Rule, error) {
	i := slices.IndexFunc(actions, func(a builtin) bool { return a.Action == r.Action })
	if i < 0 {
		return Rule{}, fmt.Errorf("there is no action %q", r.Action)
	}
	if r.Event != "" && r.Event != actions[i].Event {
		return Rule{}, fmt.Errorf("the action %s follows %s, not %s", r.Action, actions[i].Event, r.Event)
	}
	r.Event = actions[i].Event
	if r.When.Titles != "" && r.When.Titles != Movies && r.When.Titles != Series {
		return Rule{}, fmt.Errorf("a rule is about %s or %s, not %q", Movies, Series, r.When.Titles)
	}
	sizes, err := indexqual.Clean(r.When.Qualities)
	if err != nil {
		return Rule{}, err
	}
	r.When.Qualities = append([]string{}, sizes.IDs()...)
	if len(r.SkipLanguages) > 0 && r.Action != ExtractSubtitles {
		return Rule{}, errors.New("only extract_subtitles can leave languages out")
	}
	skip := []string{}
	for _, code := range r.SkipLanguages {
		known := lang.Normalize(code)
		if known == "" {
			return Rule{}, fmt.Errorf("%q is not a language code", code)
		}
		if !slices.Contains(skip, known) {
			skip = append(skip, known)
		}
	}
	r.SkipLanguages = skip
	return r, nil
}

func cleanAll(in []Rule) ([]Rule, error) {
	if len(in) > maxRules {
		return nil, fmt.Errorf("there can be at most %d rules", maxRules)
	}
	out := make([]Rule, 0, len(in))
	for i, r := range in {
		r, err := r.clean()
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (c Conditions) match(f media.File) bool {
	if c.Titles != "" && c.Titles != titlesOf(f) {
		return false
	}
	// The values were checked when the rule was saved.
	sizes, _ := indexqual.Clean(c.Qualities)
	return sizes.KeepsSize(f.FileName, f.Caption, f.MIME, f.Width, f.Height)
}

func titlesOf(f media.File) string {
	switch {
	case naming.HomeTitle(f.Caption) != "":
		return ""
	case naming.Parse(f.FileName, f.Caption).Episode:
		return Series
	}
	return Movies
}
