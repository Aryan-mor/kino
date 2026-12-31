package botinbox

import (
	"fmt"
	"strings"

	"github.com/Aryan-mor/kino/internal/naming"
)

const (
	helpText = "Send me a video, then its TMDB id or link. I add it to the library at once, ahead of the queue.\n\n" +
		"You can also send a Telegram bot link, or forward a post that holds one. I open it, send you the file, and ask before indexing a video. When such a post has a video of its own, I ask first.\n\n" +
		"Examples:\n" +
		"603\n" +
		"https://www.themoviedb.org/movie/603\n" +
		"tv 1399 S01E02\n\n" +
		"You can also write the id as the caption of the video. To correct a title, answer the video with the right id."
	noRefText        = "I found no TMDB id in that. Send a number or a themoviedb.org link."
	noVideoText      = "Send me the video first, then its TMDB id."
	goneText         = "I cannot find the video of that message. Please send it again."
	severalText      = "Several videos are waiting. Answer the right video with its id."
	severalHomeText  = "Several personal videos are waiting. Answer the right video with its name."
	badButtonText    = "That button is too old. Send the TMDB id again."
	noAccountText    = "A signed-in Telegram account is needed to open that link."
	fetchBusyText    = "Several links are already waiting. Send this one again in a moment."
	fetchWaitText    = "Opening that link. News channels wait until this is done."
	noLinkText       = "I found no bot link in that post."
	indexAskText     = "Index this video?"
	indexYesText     = "Yes, index it"
	typeMovieText    = "🎬 Movie or Series"
	typeHomeText     = "🏠 Personal Video"
	typeLinksText    = "🔗 Check Links Inside"
	confirmIndexText = "✅ Confirm & Index"
	changeSEText     = "✏️ Change S/E"
	searchAgainText  = "🔍 Search again"
)

func askTypeText(file string) string {
	return "What is this video?\n" + file
}

func askHomeNameText(file string) string {
	return "What should I name this personal video?\n" + file
}

func askIDText(file string) string {
	return "Which title is this? Send its TMDB id or link.\n" + file
}

func askKindText(tmdb int) string {
	return fmt.Sprintf("TMDB id %d is both a film and a series. Which one is it?", tmdb)
}

func askEpisodeText(title string) string {
	return title + "\nWhich episode is this? Send it like S01E02 or 1 2."
}

func confirmText(name string, year int, ref naming.Ref, file string) string {
	icon, kind := "🎬", "movie"
	if ref.Series {
		icon, kind = "📺", "episode"
	}
	head := icon + " " + titleText(name, year, ref.TMDB)
	if ref.Series {
		head += fmt.Sprintf(" — S%02dE%02d", ref.Season, ref.Episode)
	}
	lines := []string{head, fmt.Sprintf("TMDB: %d", ref.TMDB)}
	if file = strings.TrimSpace(file); file != "" {
		lines = append(lines, "File: "+file)
	}
	lines = append(lines, "", "Index this "+kind+"?")
	return strings.Join(lines, "\n")
}

func unknownText(ref naming.Ref) string {
	what := "film or series"
	switch {
	case ref.Movie:
		what = "film"
	case ref.Series:
		what = "series"
	}
	return fmt.Sprintf("TMDB has no %s with the id %d. Check the number and send it again.", what, ref.TMDB)
}

func lookupFailedText(err error) string {
	return "I could not look that title up: " + err.Error() + "\nSend the id again in a moment."
}

func workingText(it Item) string { return "⏳ Adding " + label(it) }

func addedText(it Item) string {
	if it.Home {
		return "✅ Saved to Home Videos: " + label(it)
	}
	return "✅ In the library: " + label(it)
}

func alreadyText(it Item) string { return "✅ Already in the library: " + label(it) }

func failedText(it Item, err error) string {
	if it.Home {
		return "❌ Could not add " + label(it) + "\n" + err.Error()
	}
	return "❌ Could not add " + label(it) + "\n" + err.Error() + "\nAnswer the video with the id to try again."
}

// label is a title the way a person reads it, such as "The Matrix (1999)" or "Dark (2017) S01E02".
func label(it Item) string {
	if it.Home {
		if name := strings.TrimSpace(it.Title); name != "" {
			return name
		}
		return "Home Video"
	}
	out := titleText(it.Title, it.Year, it.Ref.TMDB)
	if it.Ref.Series {
		out += fmt.Sprintf(" S%02dE%02d", it.Ref.Season, it.Ref.Episode)
	}
	return out
}

func titleText(name string, year, tmdb int) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("TMDB %d", tmdb)
	}
	if year > 0 {
		return fmt.Sprintf("%s (%d)", name, year)
	}
	return name
}
