package tgsource

import (
	"testing"

	"github.com/Aryan-mor/kino/internal/tguser"
)

// The caption names the show in full, and both files shorten it to initials.
func TestSubtitleForAVideoWhoseCaptionSpellsOutItsTitle(t *testing.T) {
	video := tguser.Post{ID: 1, DocID: 10, Name: "H.I.M.Y.M.2005.S03E09.mkv", Caption: "🎬 How I Met Your Mother"}
	subtitle := tguser.Post{ID: 2, DocID: 20, Name: "H.I.M.Y.M.2005.S03E09.srt"}
	if !SubtitleFor(video, subtitle) {
		t.Fatal("the subtitle named like its video was not taken")
	}
	subtitle.Name = "H.I.M.Y.M.2005.S03E10.srt"
	if SubtitleFor(video, subtitle) {
		t.Fatal("the subtitle of another episode was taken")
	}
}
