package subtitles

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/version"
)

const (
	openSubtitlesAPI = "https://api.opensubtitles.com/api/v1"
	// hashBlock is the part at each end of a video that goes into its hash.
	hashBlock = 64 << 10
	// quotaGuess is the wait after a used-up quota that came without the time it is back.
	quotaGuess = time.Hour
)

// siteCodes lists the codes of the languages the site splits or names differently, sorted as it asks.
var siteCodes = map[string]string{
	"az": "az-az,az-zb", "es": "ea,es,sp", "fil": "tl", "pt": "pt-br,pt-pt", "zh": "zh-cn,zh-tw",
}

// OpenSubtitles is a keyed client for opensubtitles.com. It can tell which subtitle was made for exactly
// a file. Searching is free, and downloads are counted per day.
type OpenSubtitles struct {
	http *http.Client
	key  string
	api  string

	mu sync.Mutex
	// spent is until when the downloads of the day are used up.
	spent time.Time
	// misfits are the downloads that did not fit their video, so no other one is spent on them.
	// shortcut: forgotten at a restart, keep them in the catalog if that costs too many downloads.
	misfits map[openHit]bool
}

// NewOpenSubtitles returns a client, or nil without a key.
func NewOpenSubtitles(key string) *OpenSubtitles {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	return &OpenSubtitles{
		http: &http.Client{Timeout: 30 * time.Second}, key: key, api: openSubtitlesAPI, misfits: map[openHit]bool{},
	}
}

// openHit is one subtitle file the site offers for one video. The same file can fit another cut.
type openHit struct {
	video int // the message of the video
	file  int
}

// search returns the subtitle made for exactly this file, and the best one for the same film or episode.
// Either may be nil.
func (c *OpenSubtitles) search(ctx context.Context, m Meta, q Query, code string) (exact, other *openHit, err error) {
	codes := siteCodes[code]
	if codes == "" {
		codes = code
	}
	// Encode sorts the parameters, and the site redirects a request in another order.
	params := url.Values{
		"languages":          {codes},
		"ai_translated":      {"exclude"},
		"machine_translated": {"exclude"},
		"foreign_parts_only": {"exclude"},
	}
	if q.Season > 0 && q.Episode > 0 {
		params.Set("parent_tmdb_id", strconv.Itoa(m.TMDB))
		params.Set("season_number", strconv.Itoa(q.Season))
		params.Set("episode_number", strconv.Itoa(q.Episode))
	} else {
		params.Set("tmdb_id", strconv.Itoa(m.TMDB))
	}
	// The ids still find something when the video cannot be read.
	if hash, herr := movieHash(ctx, m.URL); herr == nil && hash != "" {
		params.Set("moviehash", hash)
	}
	var body struct {
		Data []struct {
			Attributes struct {
				Language  string `json:"language"`
				Release   string `json:"release"`
				Downloads int    `json:"download_count"`
				HashMatch bool   `json:"moviehash_match"`
				Feature   struct {
					Season  int `json:"season_number"`
					Episode int `json:"episode_number"`
				} `json:"feature_details"`
				Files []struct {
					ID int `json:"file_id"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, c.api+"/subtitles?"+params.Encode(), nil, &body); err != nil {
		return nil, nil, fmt.Errorf("search: %w", err)
	}
	var bestExact, bestOther [2]int // release similarity, then how often it was downloaded
	for _, item := range body.Data {
		a := item.Attributes
		wanted := slices.ContainsFunc(strings.Split(codes, ","), func(s string) bool { return strings.EqualFold(s, a.Language) })
		// A subtitle of two discs does not fit one video.
		if !wanted || len(a.Files) != 1 || a.Files[0].ID == 0 {
			continue
		}
		if q.Season > 0 && q.Episode > 0 && (a.Feature.Season != q.Season || a.Feature.Episode != q.Episode) {
			continue
		}
		hit := openHit{video: m.MessageID, file: a.Files[0].ID}
		if c.misfit(hit) {
			continue
		}
		score := [2]int{tokenOverlap(a.Release, q.FileName), a.Downloads}
		switch {
		case a.HashMatch && (exact == nil || slices.Compare(score[:], bestExact[:]) > 0):
			exact, bestExact = &hit, score
		case !a.HashMatch && (other == nil || slices.Compare(score[:], bestOther[:]) > 0):
			other, bestOther = &hit, score
		}
	}
	return exact, other, nil
}

func (c *OpenSubtitles) misfit(hit openHit) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.misfits[hit]
}

// fetch spends one download on a hit. It returns nil when the file is not a subtitle of this video.
func (c *OpenSubtitles) fetch(ctx context.Context, hit *openHit, code string, seconds int) (*SubFile, error) {
	c.mu.Lock()
	spent := c.spent
	c.mu.Unlock()
	if time.Now().Before(spent) {
		return nil, &QuotaError{Provider: "opensubtitles", Until: spent}
	}
	request, err := json.Marshal(map[string]any{"file_id": hit.file, "sub_format": "srt"})
	if err != nil {
		return nil, err
	}
	var body struct {
		Link      string `json:"link"`
		Remaining *int   `json:"remaining"`
		Reset     string `json:"reset_time_utc"`
	}
	if err := c.call(ctx, http.MethodPost, c.api+"/download", request, &body); err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	if body.Remaining != nil && *body.Remaining <= 0 {
		c.rest(body.Reset)
	}
	data, err := c.linked(ctx, body.Link)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles download: %w", err)
	}
	file := DecodeFile("opensubtitles.srt", data, code)
	file.Text = stripAdCue(file.Text)
	if !fitsRuntime(file, seconds) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.misfits[*hit] = true
		return nil, nil
	}
	return &file, nil
}

// linked reads the file behind a download link. The link may lead to another host, so it gets no key.
func (c *OpenSubtitles) linked(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("bad link")
	}
	req.Header.Set("User-Agent", userAgent())
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxSubBytes))
}

// call sends one API request and reads its JSON answer into out. A request over the rate limit is sent
// once more.
func (c *OpenSubtitles) call(ctx context.Context, method, target string, body []byte, out any) error {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Api-Key", c.key)
		req.Header.Set("User-Agent", userAgent())
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("opensubtitles: %w", err)
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxAPIBytes))
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("opensubtitles: %w", err)
		}
		switch {
		case res.StatusCode == http.StatusOK:
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("opensubtitles: bad response: %w", err)
			}
			return nil
		case res.StatusCode == http.StatusNotAcceptable:
			var quota struct {
				Reset string `json:"reset_time_utc"`
			}
			_ = json.Unmarshal(raw, &quota)
			return &QuotaError{Provider: "opensubtitles", Until: c.rest(quota.Reset)}
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			return errOpenSubtitlesKey
		case res.StatusCode != http.StatusTooManyRequests:
			return fmt.Errorf("opensubtitles: HTTP %d", res.StatusCode)
		case attempt > 0:
			return fmt.Errorf("opensubtitles: %w", ErrLimited)
		}
		select {
		case <-time.After(1200 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

var errOpenSubtitlesKey = errors.New("opensubtitles: the key was rejected")

// rest stops downloads until the quota is back, and returns that time. Searching goes on.
func (c *OpenSubtitles) rest(reset string) time.Time {
	until, err := time.Parse(time.RFC3339, reset)
	if err != nil || !until.After(time.Now()) {
		until = time.Now().Add(quotaGuess)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spent = until
	return until
}

func userAgent() string { return "kino v" + version.Version }

// movieHash is what OpenSubtitles files a subtitle under: the size of a video plus its first and last 64
// KiB, added up as 64-bit numbers. A video shorter than the two parts has none.
func movieHash(ctx context.Context, target string) (string, error) {
	head, size, err := readPart(ctx, target, 0)
	if err != nil || size < 2*hashBlock {
		return "", err
	}
	tail, _, err := readPart(ctx, target, size-hashBlock)
	if err != nil {
		return "", err
	}
	sum := uint64(size)
	for _, part := range [][]byte{head, tail} {
		for i := 0; i+8 <= len(part); i += 8 {
			sum += binary.LittleEndian.Uint64(part[i:])
		}
	}
	return fmt.Sprintf("%016x", sum), nil
}

// readPart reads hashBlock bytes at from, and returns the size of the whole file with them.
func readPart(ctx context.Context, target string, from int64) ([]byte, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, 0, errors.New("bad stream url")
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+hashBlock-1))
	req.Header.Set(BackgroundHeader, shortRead)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, errors.New("cannot read the video")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent {
		return nil, 0, fmt.Errorf("cannot read a part of the video: HTTP %d", res.StatusCode)
	}
	_, total, _ := strings.Cut(res.Header.Get("Content-Range"), "/")
	size, err := strconv.ParseInt(total, 10, 64)
	if err != nil {
		return nil, 0, errors.New("the size of the video is unknown")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, hashBlock))
	if err != nil {
		return nil, 0, errors.New("cannot read the video")
	}
	return data, size, nil
}
