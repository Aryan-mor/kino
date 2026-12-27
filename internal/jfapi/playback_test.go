package jfapi

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

type playbackInfo struct {
	MediaSources  []mediaSource
	PlaySessionID string
}

func (r *rig) playback(method, id, query, body string) playbackInfo {
	r.Helper()
	var info playbackInfo
	decode(r.T, r.do(http.StatusOK, method, "/Items/"+id+"/PlaybackInfo"+query, body).body, &info)
	return info
}

func streamsOf(src mediaSource, kind string) (out []mediaStream) {
	for _, m := range src.MediaStreams {
		if m.Type == kind {
			out = append(out, m)
		}
	}
	return out
}

func TestPlaybackInfoOffersDirectPlayOnly(t *testing.T) {
	r := newRig(t)
	id := r.id(matrix4K)
	if res := r.do(http.StatusOK, http.MethodGet, "/Items/"+id+"/PlaybackInfo", ""); !bytes.Contains(res.body, []byte(`"TranscodingUrl":null`)) {
		t.Error("TranscodingUrl is not null")
	}
	info := r.playback(http.MethodPost, id, "?userId="+r.user.ID, `{"DeviceProfile":{"MaxStreamingBitrate":1}}`)
	if len(info.MediaSources) != 2 || info.PlaySessionID == "" {
		t.Fatalf("info = %+v", info)
	}
	src, other := info.MediaSources[0], info.MediaSources[1]
	if !src.SupportsDirectPlay || !src.SupportsDirectStream || src.SupportsTranscoding {
		t.Errorf("flags = %+v", src)
	}
	if src.Container != "mkv" || src.Size != 2*media.BlockSize+500 || src.RunTimeTicks != 1000*ticksPerSecond || src.Bitrate == 0 {
		t.Errorf("source = %+v", src)
	}
	if !strings.HasPrefix(src.DirectStreamURL, "/Videos/"+id+"/stream.mkv?static=true&mediaSourceId="+src.ID) {
		t.Errorf("url = %q", src.DirectStreamURL)
	}
	// The address works as it is given, with no header.
	if got := r.send(http.MethodGet, src.DirectStreamURL, "", nil); got.StatusCode != http.StatusOK || int64(len(got.body)) != src.Size {
		t.Errorf("the stream answered %d with %d bytes", got.StatusCode, len(got.body))
	}
	if v, a := streamsOf(src, "Video"), streamsOf(src, "Audio"); len(v) != 1 || len(a) != 1 || v[0].Height != 2160 || src.DefaultAudio == nil {
		t.Errorf("tracks = %+v %+v", v, a)
	}
	for _, m := range src.MediaStreams {
		if m.VideoRange == "" || m.VideoRangeType == "" || m.AudioSpatialFormat == "" {
			t.Errorf("strict apps refuse this track: %+v", m)
		}
	}
	if v, a := streamsOf(other, "Video"), streamsOf(other, "Audio"); v[0].Codec != "hevc" || a[0].Codec != "eac3" {
		t.Errorf("codecs = %s %s", v[0].Codec, a[0].Codec)
	}
	one := r.playback(http.MethodPost, id, "", `{"MediaSourceId":"`+other.ID+`"}`)
	if len(one.MediaSources) != 1 || one.MediaSources[0].ID != other.ID {
		t.Errorf("asking for one source gave %+v", one.MediaSources)
	}
	r.do(http.StatusNotFound, http.MethodPost, "/Items/"+id+"/PlaybackInfo?mediaSourceId=nope", "")
	r.do(http.StatusNotFound, http.MethodGet, "/Items/"+r.node(showS1E1).series().ID+"/PlaybackInfo", "")
	r.do(http.StatusBadRequest, http.MethodPost, "/Items/"+id+"/PlaybackInfo", "{")
}

func TestMeasuredTracksAreListed(t *testing.T) {
	r := newRig(t)
	err := r.server.subs.SaveProbe(r.node(matrix4K).Files[0].File, subtitles.Inspection{Seconds: 1000, Tracks: []subtitles.Track{
		{Kind: "audio", Index: 1, Codec: "truehd", Language: "en"},
		{Kind: "audio", Index: 2, Codec: "aac", Language: "fa", Title: "Dub"},
		{Kind: "subtitle", Index: 3, Codec: "hdmv_pgs_subtitle", Language: "en"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	src := r.playback(http.MethodGet, r.id(matrix4K), "", "").MediaSources[0]
	audio, subs := streamsOf(src, "Audio"), streamsOf(src, "Subtitle")
	if len(audio) != 2 || audio[0].Language != "eng" || audio[1].DisplayTitle != "Dub - AAC" {
		t.Errorf("audio = %+v", audio)
	}
	if len(subs) != 2 || subs[0].DeliveryMethod != "Embed" || subs[0].IsTextSubtitleStream || subs[1].Index != 4 || !subs[1].IsExternal {
		t.Errorf("subtitles = %+v", subs)
	}
}

func TestSubtitlesFromTheChannelAreServed(t *testing.T) {
	r := newRig(t)
	id := r.id(matrix4K)
	src := r.playback(http.MethodGet, id, "", "").MediaSources[0]
	subs := streamsOf(src, "Subtitle")
	if len(subs) != 1 {
		t.Fatalf("subtitles = %+v", subs)
	}
	sub := subs[0]
	if !sub.IsExternal || sub.DeliveryMethod != "External" || sub.Codec != "subrip" || sub.Language != "eng" || !sub.SupportsExternalStream {
		t.Errorf("subtitle = %+v", sub)
	}
	if src.DefaultSubtitle == nil || *src.DefaultSubtitle != sub.Index {
		t.Error("the subtitle in the user's language is not the default")
	}
	if res := r.send(http.MethodGet, sub.DeliveryURL, "", nil); res.StatusCode != http.StatusOK || !strings.Contains(string(res.body), "Hello") {
		t.Errorf("%s answered %d %q", sub.DeliveryURL, res.StatusCode, res.body)
	}

	files := "/Videos/" + id + "/" + src.ID + "/Subtitles/"
	base := fmt.Sprint(files, sub.Index)
	for path, want := range map[string]string{
		"/Stream":               "00:00:01,000 --> 00:00:02,000",
		"/Stream.srt":           "00:00:01,000 --> 00:00:02,000",
		"/Stream.subrip":        "00:00:01,000 --> 00:00:02,000",
		"/Stream.vtt":           "WEBVTT",
		"/0/Stream.vtt":         "00:01:00.000 --> 00:01:02.000",
		"/300000000/Stream.vtt": "00:00:30.000 --> 00:00:32.000",
		"/Stream.js":            `"TrackEvents"`,
	} {
		if res := r.do(http.StatusOK, http.MethodGet, base+path, ""); !strings.Contains(string(res.body), want) {
			t.Errorf("%s = %q, want %q in it", path, res.body, want)
		}
	}
	if res := r.do(http.StatusOK, http.MethodGet, base+"/Stream.vtt", ""); !strings.HasPrefix(res.Header.Get("Content-Type"), "text/vtt") {
		t.Errorf("type = %q", res.Header.Get("Content-Type"))
	}
	r.do(http.StatusBadRequest, http.MethodGet, base+"/Stream.exe", "")
	r.do(http.StatusNotFound, http.MethodGet, files+"99/Stream.srt", "")
	r.do(http.StatusNotFound, http.MethodGet, files+"0/Stream.srt", "") // the picture
}

func TestAnotherChannelsVideoDoesNotGetTheSubtitle(t *testing.T) {
	r := newRig(t)
	f := r.node(matrix4K).Files[0].File
	f.ChannelID++
	if tracks, err := r.server.subs.List(t.Context(), f); err != nil || len(tracks) != 0 {
		t.Errorf("tracks = %+v, %v", tracks, err)
	}
}

func TestStreamAnswersByteRanges(t *testing.T) {
	r := newRig(t)
	const size = 2*media.BlockSize + 500
	all := fileBytes(size)
	path := "/Videos/" + r.id(arrival) + "/stream"
	for _, want := range []struct {
		header     string
		start, end int64
	}{
		{"bytes=0-99", 0, 100},
		{"bytes=1048570-1048585", 1048570, 1048586}, // across two blocks
		{"bytes=2097152-", 2 * media.BlockSize, size},
		{"bytes=-10", size - 10, size},
	} {
		res := r.send(http.MethodGet, path+".mp4?Static=true", "", map[string]string{"Range": want.header})
		if res.StatusCode != http.StatusPartialContent || !bytes.Equal(res.body, all[want.start:want.end]) {
			t.Errorf("%s answered %d with %d bytes", want.header, res.StatusCode, len(res.body))
		}
		if got := res.Header.Get("Content-Range"); got != fmt.Sprintf("bytes %d-%d/%d", want.start, want.end-1, size) {
			t.Errorf("%s: Content-Range = %q", want.header, got)
		}
	}
	if res := r.send(http.MethodGet, path, "", map[string]string{"Range": "bytes=99999999-"}); res.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range past the end answered %d", res.StatusCode)
	}
	if res := r.send(http.MethodGet, path, "", nil); res.StatusCode != http.StatusOK || !bytes.Equal(res.body, all) {
		t.Errorf("the whole file answered %d with %d bytes", res.StatusCode, len(res.body))
	}
	head := r.send(http.MethodHead, path, "", nil)
	if head.ContentLength != size || head.Header.Get("Accept-Ranges") != "bytes" || head.Header.Get("Content-Type") != "video/x-matroska" {
		t.Errorf("HEAD = %d %v", head.ContentLength, head.Header)
	}
	r.do(http.StatusOK, http.MethodGet, "/Items/"+r.id(arrival)+"/Download", "")
	for _, missing := range []string{"/Videos/" + r.id(arrival) + "/master.m3u8", "/Videos/nope/stream", path + "?mediaSourceId=nope"} {
		r.do(http.StatusNotFound, http.MethodGet, missing, "")
	}
}

func (r *rig) report(event, id string, seconds int64) {
	r.Helper()
	body := fmt.Sprintf(`{"ItemId":%q,"PositionTicks":%d,"PlayMethod":"DirectPlay","CanSeek":true}`, id, seconds*ticksPerSecond)
	r.do(http.StatusNoContent, http.MethodPost, "/Sessions/Playing"+event, body)
}

func TestProgressIsKeptAndResumed(t *testing.T) {
	r := newRig(t)
	film, episode := r.id(arrival), r.id(showS1E1)
	resume := "/Users/" + r.user.ID + "/Items/Resume?MediaTypes=Video"
	r.wantNames(resume, "")

	r.report("", film, 0)
	r.report("/Progress", film, 10) // too early to be worth resuming
	r.wantNames(resume, "")
	r.report("/Progress", film, 400)
	data := r.item(film).UserData
	if data.PlaybackPositionTicks != 400*ticksPerSecond || *data.PlayedPercentage != 40 || data.PlayCount != 1 || data.Played || data.LastPlayedDate == "" {
		t.Errorf("state = %+v", data)
	}
	r.wantNames(resume, "Arrival")
	r.wantNames("/UserItems/Resume", "Arrival")
	r.wantNames("/Items?Recursive=true&Filters=IsResumable", "Arrival")

	r.report("/Progress", episode, 300)
	if page := r.list(resume); page.TotalRecordCount != 2 {
		t.Errorf("%d items to resume", page.TotalRecordCount)
	}
	r.wantNames(resume+"&IncludeItemTypes=Episode", "Pilot")
	r.wantNames("/Shows/NextUp", "Pilot") // left in the middle, so it is still the next one

	r.report("/Stopped", film, 950)
	if data := r.item(film).UserData; !data.Played || data.PlaybackPositionTicks != 0 {
		t.Errorf("after the end = %+v", data)
	}
	r.wantNames(resume, "Pilot")
	r.do(http.StatusNoContent, http.MethodPost, "/Sessions/Playing/Stopped", `{"ItemId":"`+episode+`"}`)
	if data := r.item(episode).UserData; data.PlaybackPositionTicks != 300*ticksPerSecond {
		t.Errorf("a report without a position changed it to %d", data.PlaybackPositionTicks)
	}
	r.do(http.StatusNotFound, http.MethodPost, "/Sessions/Playing", `{"ItemId":"nope"}`)
	r.do(http.StatusBadRequest, http.MethodPost, "/Sessions/Playing", `[`)
}

func TestMarkingPlayed(t *testing.T) {
	r := newRig(t)
	path, film := "/Users/"+r.user.ID+"/PlayedItems/", r.id(arrival)
	change := func(method, id string) (data userData) {
		r.Helper()
		decode(t, r.do(http.StatusOK, method, path+id+"?DatePlayed=2024-05-01T10:00:00.000Z", "").body, &data)
		return data
	}
	if data := change(http.MethodPost, film); !data.Played || data.PlayCount != 1 || !strings.HasPrefix(data.LastPlayedDate, "2024-05-01T10:00:00") {
		t.Errorf("marked = %+v", data)
	}
	r.wantNames("/Items?Recursive=true&IncludeItemTypes=Movie&Filters=IsUnplayed", "The Matrix")
	r.wantNames("/Items?Recursive=true&IncludeItemTypes=Movie&IsPlayed=true", "Arrival")
	if data := change(http.MethodDelete, film); data.Played || data.PlayCount != 0 || data.LastPlayedDate != "" {
		t.Errorf("unmarked = %+v", data)
	}

	season := r.node(showS1E1).Parent
	if data := change(http.MethodPost, season.ID); !data.Played || *data.UnplayedItemCount != 0 {
		t.Errorf("season = %+v", data)
	}
	if !r.item(r.id(showS1E2)).UserData.Played {
		t.Error("marking a season left an episode unplayed")
	}
	if left := r.item(season.Parent.ID).UserData; left.Played || *left.UnplayedItemCount != 2 {
		t.Errorf("series = %+v", left)
	}
}

func TestEachUserHasTheirOwnProgress(t *testing.T) {
	r := newRig(t)
	r.report("/Progress", r.id(arrival), 400)
	ann, err := r.store.CreateUser(t.Context(), "ann", "secret", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.token, err = r.store.IssueToken(t.Context(), ann.ID, Device{}); err != nil {
		t.Fatal(err)
	}
	r.wantNames("/Items/Resume", "")
}

// Fladder asks for /Videos/{MediaSource.Id}/stream, as stock Jellyfin allows.
func TestStreamByMediaSourceID(t *testing.T) {
	r := newRig(t)
	info := r.playback(http.MethodGet, r.id(matrix4K), "", "")
	if len(info.MediaSources) != 2 {
		t.Fatalf("sources = %d", len(info.MediaSources))
	}
	for _, src := range info.MediaSources {
		for _, q := range []string{"?Static=true&mediaSourceId=" + src.ID, ""} {
			got := r.send(http.MethodGet, "/Videos/"+src.ID+"/stream"+q, "", nil)
			if got.StatusCode != http.StatusOK || int64(len(got.body)) != src.Size {
				t.Errorf("%s%s answered %d with %d bytes, want %d", src.ID, q, got.StatusCode, len(got.body), src.Size)
			}
		}
	}
}

func TestTheSubtitleThatIsOnAtFirst(t *testing.T) {
	audio := func(code string) mediaStream { return mediaStream{Type: "Audio", Index: 1, Language: iso3(code)} }
	text := func(index int, code string) mediaStream {
		return mediaStream{Type: "Subtitle", Index: index, Language: iso3(code)}
	}
	forced := text(2, "fa")
	forced.IsForced = true
	s := &Server{opts: Options{Languages: []string{"fa", "en"}}}
	for name, tc := range map[string]struct {
		streams []mediaStream
		want    int // 0 for none
	}{
		"the preferred language":            {[]mediaStream{audio("de"), text(2, "en"), text(3, "fa")}, 3},
		"the next language":                 {[]mediaStream{audio("de"), text(2, "en")}, 2},
		"sound in the preferred language":   {[]mediaStream{audio("fa"), text(2, "en")}, 0},
		"sound and subtitle in it":          {[]mediaStream{audio("fa"), text(2, "en"), text(3, "fa")}, 3},
		"a forced track is not a full one":  {[]mediaStream{audio("de"), forced, text(3, "en")}, 3},
		"a language that was not asked for": {[]mediaStream{audio("de"), text(2, "tr")}, 0},
	} {
		sound, subtitle := s.defaultStreams(tc.streams)
		got := 0
		if subtitle != nil {
			got = *subtitle
		}
		if got != tc.want || sound == nil || *sound != 1 {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}
