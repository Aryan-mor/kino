package naming

import "testing"

const show = "The Good, the Bad & the Corny: Radioactive (2021)\n"

func TestSeriesWithoutAnEpisodeIsNotAFilm(t *testing.T) {
	for _, caption := range []string{
		show + "https://www.themoviedb.org/tv/197890-radioactive",
		show + "https://www.themoviedb.org/tv/197890/season/1\nقسمت هشتم",
	} {
		p := Parse("chunk.mp4", caption)
		if !p.SeriesOnly || p.TMDBID != 197890 || p.ID() != 0 {
			t.Errorf("Parse(%q) = %+v", caption, p)
		}
		want := "Movies/The Good, the Bad & the Corny - Radioactive (2021)/The Good, the Bad & the Corny - Radioactive (2021).strm"
		if got := p.RelPath(42, ""); got != want {
			t.Errorf("RelPath = %q", got)
		}
		if tag := LookupTag(p); tag != "" {
			t.Errorf("LookupTag = %q", tag)
		}
	}
}

func TestAnEpisodeOrAFilmLinkSettlesASeriesLink(t *testing.T) {
	series := "https://www.themoviedb.org/tv/197890\n"
	for caption, episode := range map[string]bool{
		series + "قسمت 8": true,
		series + "https://www.themoviedb.org/tv/197890/season/1/episode/8": true,
		series + "https://www.themoviedb.org/movie/603":                    false,
	} {
		p := Parse("chunk.mp4", caption)
		if p.SeriesOnly || p.Episode != episode || p.ID() == 0 {
			t.Errorf("Parse(%q) = %+v", caption, p)
		}
	}
}

func TestUnlinkedID(t *testing.T) {
	for _, c := range []struct {
		file, caption string
		unlinked      bool
	}{
		{"clip.mkv", "tmdb 603", true},
		{"The Matrix (1999) [tmdbid-603].mkv", "", true},
		{"clip.mkv", "https://www.themoviedb.org/movie/603", false},
		{"clip.mkv", "#tm_m_603", true},
		{"clip.mkv", "#tm_tv_1399_1_2", false},
		{"clip.mkv", "", false},
	} {
		if p := Parse(c.file, c.caption); p.UnlinkedID != c.unlinked {
			t.Errorf("Parse(%q, %q).UnlinkedID = %v", c.file, c.caption, p.UnlinkedID)
		}
	}
}

func TestASpecialsLinkNamesAnEpisode(t *testing.T) {
	link := "https://www.themoviedb.org/tv/197890/season/0/episode/3"
	p := Parse("chunk.mp4", show+link)
	if !p.Episode || p.SeriesOnly || p.Season != 0 || p.Number != 3 || p.ID() != 197890 {
		t.Errorf("Parse = %+v", p)
	}
	if !HintReady(link) {
		t.Error("HintReady = false")
	}
	// A film link after it does not replace the episode already named.
	if p := Parse("chunk.mp4", link+"\nhttps://www.themoviedb.org/movie/603"); p.ID() != 197890 {
		t.Errorf("ID = %d", p.ID())
	}
}
