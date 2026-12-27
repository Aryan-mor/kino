package naming

import "testing"

func TestParseReadsTheLookupHashtag(t *testing.T) {
	for _, tc := range []struct {
		caption          string
		tmdb             int
		episode          bool
		season, numberOf int
	}{
		{"Ebenezer\n#tm_m_1567605", 1567605, false, 0, 0},
		{"#tm_m_603_en_fa", 603, false, 0, 0},
		{"#tm_tv_1396_2_5", 1396, true, 2, 5},
		{"#tm_m_603\n#tm_m_603_fa", 603, false, 0, 0},
		{"#tm_m_603 #tm_m_604", 0, false, 0, 0},
		{"https://www.themoviedb.org/movie/11\n#tm_m_603", 11, false, 0, 0},
	} {
		p := Parse("film.mkv", tc.caption)
		if p.TMDBID != tc.tmdb || p.Episode != tc.episode || p.Season != tc.season || p.Number != tc.numberOf {
			t.Errorf("Parse(%q) = tmdb %d episode %v S%dE%d", tc.caption, p.TMDBID, p.Episode, p.Season, p.Number)
		}
	}
	// A reply to an accepted file is deleted, so a hashtag alone must not make it a hint.
	if HintReady("so good #tm_m_603") {
		t.Error("a hashtag was taken as a hint")
	}
}
