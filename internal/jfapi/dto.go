package jfapi

import (
	"cmp"
	"context"
	"math"
	"path"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	ticksPerSecond = 10_000_000
	timeLayout     = "2006-01-02T15:04:05.0000000Z"

	posterRatio = 2.0 / 3
	stillRatio  = 16.0 / 9
)

// itemDTO is Jellyfin's BaseItemDto, with the fields Kino can fill.
type itemDTO struct {
	Name              string            `json:"Name"`
	OriginalTitle     string            `json:"OriginalTitle,omitempty"`
	ServerID          string            `json:"ServerId"`
	ID                string            `json:"Id"`
	Etag              string            `json:"Etag"`
	DateCreated       string            `json:"DateCreated,omitempty"`
	CanDelete         bool              `json:"CanDelete"`
	CanDownload       bool              `json:"CanDownload"`
	Container         string            `json:"Container,omitempty"`
	SortName          string            `json:"SortName"`
	PremiereDate      string            `json:"PremiereDate,omitempty"`
	MediaSources      []mediaSource     `json:"MediaSources,omitempty"`
	MediaStreams      []mediaStream     `json:"MediaStreams,omitempty"`
	Path              string            `json:"Path,omitempty"`
	Overview          string            `json:"Overview,omitempty"`
	Taglines          []string          `json:"Taglines"`
	Genres            []string          `json:"Genres"`
	GenreItems        []nameID          `json:"GenreItems"`
	CommunityRating   float64           `json:"CommunityRating,omitempty"`
	RunTimeTicks      int64             `json:"RunTimeTicks,omitempty"`
	PlayAccess        string            `json:"PlayAccess"`
	ProductionYear    int               `json:"ProductionYear,omitempty"`
	IndexNumber       *int              `json:"IndexNumber,omitempty"`
	ParentIndexNumber *int              `json:"ParentIndexNumber,omitempty"`
	ProviderIDs       map[string]string `json:"ProviderIds"`
	IsHD              bool              `json:"IsHD,omitempty"`
	Width             int               `json:"Width,omitempty"`
	Height            int               `json:"Height,omitempty"`
	IsFolder          bool              `json:"IsFolder"`
	ParentID          string            `json:"ParentId,omitempty"`
	PlaylistItemID    string            `json:"PlaylistItemId,omitempty"`
	Type              string            `json:"Type"`
	People            []personDTO       `json:"People"`
	Studios           []nameID          `json:"Studios"`
	Tags              []string          `json:"Tags"`
	UserData          userData          `json:"UserData"`
	ChildCount        *int              `json:"ChildCount,omitempty"`
	RecursiveCount    *int              `json:"RecursiveItemCount,omitempty"`
	SeriesName        string            `json:"SeriesName,omitempty"`
	SeriesID          string            `json:"SeriesId,omitempty"`
	SeasonID          string            `json:"SeasonId,omitempty"`
	SeasonName        string            `json:"SeasonName,omitempty"`
	Status            string            `json:"Status,omitempty"`
	CollectionType    string            `json:"CollectionType,omitempty"`
	AspectRatio       float64           `json:"PrimaryImageAspectRatio,omitempty"`
	SeriesPrimaryTag  string            `json:"SeriesPrimaryImageTag,omitempty"`
	ParentBackdropID  string            `json:"ParentBackdropItemId,omitempty"`
	ParentBackdrops   []string          `json:"ParentBackdropImageTags,omitempty"`
	ImageTags         map[string]string `json:"ImageTags"`
	BackdropTags      []string          `json:"BackdropImageTags"`
	ImageBlurHashes   struct{}          `json:"ImageBlurHashes"`
	LocationType      string            `json:"LocationType"`
	MediaType         string            `json:"MediaType"`
	VideoType         string            `json:"VideoType,omitempty"`
	DisplayPrefsID    string            `json:"DisplayPreferencesId"`
}

type nameID struct {
	Name string `json:"Name"`
	ID   string `json:"Id"`
}

// personDTO is someone's part in a title.
type personDTO struct {
	nameID
	Role     string `json:"Role,omitempty"`
	Type     string `json:"Type"`
	ImageTag string `json:"PrimaryImageTag,omitempty"`
}

// userData is what one user did with an item. For a series or season it sums its episodes up.
type userData struct {
	PlayedPercentage      *float64 `json:"PlayedPercentage,omitempty"`
	UnplayedItemCount     *int     `json:"UnplayedItemCount,omitempty"`
	PlaybackPositionTicks int64    `json:"PlaybackPositionTicks"`
	PlayCount             int      `json:"PlayCount"`
	IsFavorite            bool     `json:"IsFavorite"`
	LastPlayedDate        string   `json:"LastPlayedDate,omitempty"`
	Played                bool     `json:"Played"`
	Key                   string   `json:"Key"`
	ItemID                string   `json:"ItemId"`
}

// queryResult is a page of a list.
type queryResult[T any] struct {
	Items            []T `json:"Items"`
	TotalRecordCount int `json:"TotalRecordCount"`
	StartIndex       int `json:"StartIndex"`
}

func resultOf[T any](items []T) queryResult[T] {
	if items == nil {
		items = []T{}
	}
	return queryResult[T]{Items: items, TotalRecordCount: len(items)}
}

func jsonTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeLayout)
}

func jsonDate(date string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return ""
	}
	return jsonTime(t)
}

// facts are the parts of an item that come from TMDB, whatever kind of item it is.
type facts struct {
	name, original, overview, tagline, date, status, imdb string
	rating                                                float64
	minutes, tmdb                                         int
	genres, studios                                       []string
	poster, backdrop, still                               string
}

func (s *Server) facts(n *node) facts {
	f := facts{name: n.Name}
	r := s.details.get(n)
	switch n.Kind {
	case kindMovie, kindSeries:
		f.tmdb = s.details.tmdbID(n)
		if t := r.Title; t != nil {
			f.name, f.original, f.overview, f.tagline = firstOf(t.Name, n.Name), t.Original, t.Overview, t.Tagline
			f.date, f.status, f.imdb, f.rating = t.Date, seriesStatus(t.Status), t.IMDb, t.Rating
			f.minutes, f.genres, f.studios, f.poster, f.backdrop = t.Minutes, t.Genres, t.Studios, t.Poster, t.Backdrop
		}
	case kindSeason:
		if t := r.Season; t != nil {
			f.name, f.overview, f.date, f.poster = firstOf(t.Name, n.Name), t.Overview, t.Date, t.Poster
		}
	case kindEpisode:
		if e := s.details.get(n.Parent).episode(n.Number); e != nil {
			f.name, f.overview, f.date, f.still = firstOf(e.Name, n.Name), e.Overview, e.Date, e.Still
			f.minutes, f.rating = e.Minutes, e.Rating
		}
	}
	return f
}

// seriesStatus maps TMDB's words to the two Jellyfin has.
func seriesStatus(status string) string {
	switch status {
	case "Ended", "Canceled":
		return "Ended"
	case "Returning Series", "In Production", "Planned", "Pilot":
		return "Continuing"
	}
	return ""
}

// seconds is the running time of a file, from the best source that has one. A
// probe writes what it measured into the catalog.
func (s *Server) seconds(n *node, f media.File) int {
	return cmp.Or(fileSeconds(f), s.facts(n).minutes*60)
}

// fileSeconds is the measured length of a file, or zero when nobody measured it.
func fileSeconds(f media.File) int {
	if f.DurationSeconds > 0 {
		return f.DurationSeconds
	}
	if meta, ok := sign.ParseCaption(f.Caption); ok && meta.Duration > 0 {
		return meta.Duration
	}
	return 0
}

func (s *Server) runtimeTicks(n *node) int64 {
	if n.folder() || n.Kind == kindPhoto {
		return 0
	}
	return int64(s.seconds(n, n.Files[0].File)) * ticksPerSecond
}

// userDataOf sums up the episodes of a folder. A title without episodes counts as unplayed.
func (s *Server) userDataOf(n *node, plays map[string]PlayState) userData {
	p := plays[n.ID]
	d := userData{
		PlaybackPositionTicks: p.PositionTicks, PlayCount: p.PlayCount, IsFavorite: p.Favorite,
		LastPlayedDate: jsonTime(p.LastPlayed), Played: p.Played, Key: n.ID, ItemID: n.ID,
	}
	if !n.folder() {
		if total := s.runtimeTicks(n); total > 0 && p.PositionTicks > 0 {
			pct := min(100*float64(p.PositionTicks)/float64(total), 100)
			d.PlayedPercentage = &pct
		}
		return d
	}
	leaves := n.leaves()
	unplayed := 0
	for _, leaf := range leaves {
		if !plays[leaf.ID].Played {
			unplayed++
		}
	}
	d.UnplayedItemCount = &unplayed
	d.Played = len(leaves) > 0 && unplayed == 0
	if len(leaves) > 0 {
		pct := math.Round(100 * float64(len(leaves)-unplayed) / float64(len(leaves)))
		d.PlayedPercentage = &pct
	}
	return d
}

func collectionType(n *node) string {
	switch n.Key {
	case "view:movies":
		return "movies"
	case "view:shows":
		return "tvshows"
	case "view:home":
		return "homevideos"
	case playlistsKey:
		return "playlists"
	case collectionsKey:
		return "boxsets"
	}
	return ""
}

// item draws an item without its media sources.
func (s *Server) item(n *node, plays map[string]PlayState) itemDTO {
	f := s.facts(n)
	year := n.Year
	if y := tmdb.Year(f.date); y > 0 {
		year = y
	}
	d := itemDTO{
		Name: f.name, OriginalTitle: f.original, ServerID: s.id, ID: n.ID, Etag: n.ID,
		DateCreated: jsonTime(n.Added), CanDelete: n.Deletable, CanDownload: !n.folder(), SortName: s.sortName(n),
		PremiereDate: jsonDate(f.date), Overview: f.overview, Taglines: []string{}, Genres: []string{},
		GenreItems: []nameID{}, CommunityRating: math.Round(f.rating*10) / 10, RunTimeTicks: s.runtimeTicks(n),
		PlayAccess: "Full", ProductionYear: year, ProviderIDs: providerIDs(f), IsFolder: n.folder(), Type: n.Kind,
		People: []personDTO{}, Studios: []nameID{}, Tags: []string{}, UserData: s.userDataOf(n, plays),
		Status: f.status, CollectionType: collectionType(n), ImageTags: map[string]string{}, BackdropTags: []string{},
		LocationType: "FileSystem", MediaType: mediaType(n), DisplayPrefsID: n.ID,
	}
	if f.tagline != "" {
		d.Taglines = []string{f.tagline}
	}
	for _, g := range f.genres {
		d.Genres = append(d.Genres, g)
		d.GenreItems = append(d.GenreItems, nameID{g, s.facetID(facetGenre, g)})
	}
	for _, studio := range f.studios {
		d.Studios = append(d.Studios, nameID{studio, s.facetID(facetStudio, studio)})
	}
	if n.Parent != nil {
		d.ParentID = n.Parent.ID
	}
	if n.folder() {
		children, leaves := len(n.Children), len(n.leaves())
		d.ChildCount, d.RecursiveCount = &children, &leaves
	} else {
		file := n.Files[0].File
		d.Container, d.Path = container(file), displayPath(file)
		d.Width, d.Height, d.IsHD = file.Width, file.Height, file.Height >= 720
		if n.Kind != kindPhoto {
			d.VideoType = "VideoFile"
		}
	}
	s.placeInSeries(&d, n)
	s.tagImages(&d, n)
	return d
}

// credits are the cast and crew of a film or series, as TMDB gave them.
func (s *Server) credits(n *node) []tmdb.Credit {
	if title := s.details.get(n).Title; title != nil {
		return title.People
	}
	return nil
}

func (s *Server) people(n *node) []personDTO {
	out := []personDTO{}
	for _, c := range s.credits(n) {
		out = append(out, personDTO{nameID{c.Name, s.facetID(facetPerson, itoa(c.ID))}, c.Role, c.Job, portraitOf(c).tag()})
	}
	return out
}

func (s *Server) sortName(n *node) string {
	named := *n
	named.Name = s.facts(n).name
	return named.sortName()
}

func (s *Server) placeInSeries(d *itemDTO, n *node) {
	series := n.series()
	if series == nil || series == n {
		return
	}
	d.SeriesName, d.SeriesID = s.facts(series).name, series.ID
	season, number := n.Season, n.Number
	if n.Kind == kindSeason {
		d.IndexNumber = &season
		return
	}
	d.IndexNumber, d.ParentIndexNumber = &number, &season
	d.SeasonID, d.SeasonName = n.Parent.ID, s.facts(n.Parent).name
}

func (s *Server) tagImages(d *itemDTO, n *node) {
	if tag := s.primaryImage(n).tag(); tag != "" {
		d.ImageTags["Primary"] = tag
		d.AspectRatio = posterRatio
		if n.Kind == kindEpisode || n.Kind == kindVideo {
			d.AspectRatio = stillRatio
		}
	}
	if tag := s.backdropImage(n).tag(); tag != "" {
		d.BackdropTags = []string{tag}
	}
	if series := n.series(); series != nil && series != n {
		d.SeriesPrimaryTag = s.primaryImage(series).tag()
		if tag := s.backdropImage(series).tag(); tag != "" {
			d.ParentBackdropID, d.ParentBackdrops = series.ID, []string{tag}
		}
	}
}

func providerIDs(f facts) map[string]string {
	out := map[string]string{}
	if f.tmdb > 0 {
		out["Tmdb"] = itoa(f.tmdb)
	}
	if f.imdb != "" {
		out["Imdb"] = f.imdb
	}
	return out
}

func mediaType(n *node) string {
	switch n.Kind {
	case kindMovie, kindEpisode, kindVideo, kindPlaylist:
		return "Video"
	case kindPhoto:
		return "Photo"
	}
	return "Unknown"
}

// displayPath is a path clients may show. It is not a real one.
func displayPath(f media.File) string {
	return "/" + strings.TrimSuffix(f.RelPath, path.Ext(f.RelPath)) + "." + container(f)
}

// items draws a list for one user.
func (s *Server) items(ctx context.Context, userID string, nodes []*node) ([]itemDTO, error) {
	plays, err := s.store.PlayStates(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]itemDTO, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, s.item(n, plays))
	}
	return out, nil
}
