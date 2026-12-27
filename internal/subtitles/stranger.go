package subtitles

import (
	"context"
	"strings"

	"github.com/Aryan-mor/kino/internal/lang"
)

// minCues is the fewest lines a whole subtitle has. A file of forced lines or an advert has fewer.
const minCues = 20

// SharedSource finds subtitles other installations posted. A miss and a failure are both nil.
type SharedSource interface {
	Lookup(ctx context.Context, m Meta, language string, machine bool, seconds int) *SubFile
}

// Plausible reports that a file from a stranger is a whole subtitle in the language that can fit a
// video of this running time.
func Plausible(f SubFile, language string, seconds int) bool {
	var cues int
	switch f.Ext {
	case ".srt":
		cues = strings.Count(f.Text, "-->")
	case ".ass":
		cues = strings.Count(f.Text, "Dialogue:")
	}
	return cues >= minCues && lang.IsLanguage(language, f.Text) && fitsRuntime(f, seconds)
}
