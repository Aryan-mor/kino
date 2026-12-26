package jfapi

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// libraryTTL is how long a reading of the catalog is used. New files show up after at most this.
const libraryTTL = 10 * time.Second

// Kinds of items, as Jellyfin names them.
const (
	kindFolder   = "CollectionFolder"
	kindMovie    = "Movie"
	kindSeries   = "Series"
	kindSeason   = "Season"
	kindEpisode  = "Episode"
	kindVideo    = "Video"
	kindPhoto    = "Photo"
	kindPlaylist = "Playlist"
	kindBoxSet   = "BoxSet"
)

var (
	// A title folder is written by naming.Parsed.RelPath: Title (Year) [tmdbid-N].
	reTitleFolder = regexp.MustCompile(`^(.*?)(?: \((\d{4})\))?(?: \[tmdbid-(\d+)\])?$`)
	reEpisodeFile = regexp.MustCompile(`S(\d+)E(\d+)`)
	reHomeTail    = regexp.MustCompile(` tg\d+$`)
	reArticle     = regexp.MustCompile(`^(the|a|an) `)
)

// Files lists the videos of a channel.
type Files interface {
	All(ctx context.Context) ([]media.File, error)
}

// version is one file of an item. A film in two sizes has two.
type version struct {
	ID   string
	File media.File
}

// node is one item of the library.
type node struct {
	ID       string
	Kind     string
	Key      string // what the id is made from, and the key of its metadata
	Name     string
	Year     int
	TMDB     int
	Season   int
	Number   int
	Added    time.Time
	Parent   *node
	Children []*node
	Files    []version // best picture first

	Deletable bool            // by the viewer
	Art       tmdb.Collection // pictures of a TMDB collection
}

func (n *node) folder() bool { return len(n.Files) == 0 }

func (n *node) series() *node {
	for p := n; p != nil; p = p.Parent {
		if p.Kind == kindSeries {
			return p
		}
	}
	return nil
}

// leaves returns every playable item below n, in viewing order. A playable item is its own leaf.
func (n *node) leaves() []*node {
	if !n.folder() {
		return []*node{n}
	}
	var out []*node
	for _, c := range n.Children {
		out = append(out, c.leaves()...)
	}
	return out
}

// below returns every item under n, not n itself.
func (n *node) below() []*node {
	var out []*node
	for _, c := range n.Children {
		out = append(out, c)
		out = append(out, c.below()...)
	}
	return out
}

func (n *node) sortName() string {
	return reArticle.ReplaceAllString(strings.ToLower(n.Name), "")
}

// version returns the file with this id. The item's own id, or none, means the best one.
func (n *node) version(id string) (version, bool) {
	if len(n.Files) == 0 {
		return version{}, false
	}
	if id == "" || id == n.ID {
		return n.Files[0], true
	}
	for _, v := range n.Files {
		if v.ID == id {
			return v, true
		}
	}
	return version{}, false
}

// snapshot is one reading of the catalog.
type snapshot struct {
	views []*node
	byID  map[string]*node
	files map[fileKey]*node
}

type fileKey struct {
	channel int64
	message int
}

func (s *snapshot) all() []*node {
	var out []*node
	for _, v := range s.views {
		out = append(out, v.below()...)
	}
	return out
}

// present returns the items that are in the library, in the order of their ids.
func (s *snapshot) present(ids []string) []*node {
	var out []*node
	for _, id := range ids {
		if n := s.byID[id]; n != nil {
			out = append(out, n)
		}
	}
	return out
}

// library turns catalogs into items.
type library struct {
	sources []Files
	secret  []byte

	mu    sync.Mutex
	snap  *snapshot
	at    time.Time
	tmdbs map[fileKey]captionID
}

// captionID remembers the TMDB id of a caption, because parsing thousands of them takes a while.
type captionID struct {
	name, caption string
	tmdb          int
}

// id is a keyed hash, so an id cannot be worked out from a title or a message number. It looks
// like the 32 digits of a Jellyfin id.
func (l *library) id(key string) string {
	mac := hmac.New(sha256.New, l.secret)
	mac.Write([]byte(key))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// normalID accepts an id with or without dashes.
func normalID(id string) string { return strings.ToLower(strings.ReplaceAll(id, "-", "")) }

func (l *library) snapshot(ctx context.Context) (*snapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.snap != nil && time.Since(l.at) < libraryTTL {
		return l.snap, nil
	}
	b := &builder{lib: l, nodes: map[string]*node{}, known: map[fileKey]captionID{}}
	movies := b.node(nil, kindFolder, "view:movies", "Movies")
	shows := b.node(nil, kindFolder, "view:shows", "Shows")
	home := b.node(nil, kindFolder, "view:home", "Home")
	for _, src := range l.sources {
		files, err := src.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			b.add(movies, shows, home, f)
		}
	}
	snap := &snapshot{views: []*node{movies, shows, home}, byID: map[string]*node{}, files: map[fileKey]*node{}}
	for _, v := range snap.views {
		finish(v)
		snap.byID[v.ID] = v
	}
	for _, n := range snap.all() {
		snap.byID[n.ID] = n
		for _, v := range n.Files {
			snap.files[fileKey{v.File.ChannelID, v.File.MessageID}] = n
			// Players such as Fladder use a media source id where an item id belongs.
			snap.byID[v.ID] = n
		}
	}
	l.snap, l.at, l.tmdbs = snap, time.Now(), b.known
	return snap, nil
}

type builder struct {
	lib   *library
	nodes map[string]*node
	known map[fileKey]captionID
}

func (b *builder) node(parent *node, kind, key, name string) *node {
	if n := b.nodes[key]; n != nil {
		return n
	}
	n := &node{ID: b.lib.id(key), Kind: kind, Key: key, Name: name, Parent: parent}
	b.nodes[key] = n
	if parent != nil {
		parent.Children = append(parent.Children, n)
	}
	return n
}

// titled returns the film or series of a title folder.
func (b *builder) titled(view *node, kind, folder string, f media.File) *node {
	n := b.node(view, kind, strings.ToLower(kind)+":"+folder, folder)
	if m := reTitleFolder.FindStringSubmatch(folder); m != nil && m[1] != "" {
		n.Name = m[1]
		n.Year, _ = strconv.Atoi(m[2])
		if id, _ := strconv.Atoi(m[3]); id > 0 {
			n.TMDB = id
		}
	}
	// A caption edited after the file was added can name the title, while the folder stays.
	if n.TMDB == 0 {
		n.TMDB = b.captionTMDB(f)
	}
	return n
}

func (b *builder) captionTMDB(f media.File) int {
	key := fileKey{f.ChannelID, f.MessageID}
	got, ok := b.lib.tmdbs[key]
	if !ok || got.name != f.FileName || got.caption != f.Caption {
		got = captionID{f.FileName, f.Caption, naming.Parse(f.FileName, f.Caption).TMDBID}
	}
	b.known[key] = got
	return got.tmdb
}

// add files a video under the path the indexer gave it. Music is not part of the library.
func (b *builder) add(movies, shows, home *node, f media.File) {
	parts := strings.Split(f.RelPath, "/")
	var n *node
	switch {
	case parts[0] == "Movies" && len(parts) == 3:
		n = b.titled(movies, kindMovie, parts[1], f)
	case parts[0] == "Shows" && len(parts) == 4:
		m := reEpisodeFile.FindStringSubmatch(parts[3])
		if m == nil {
			return
		}
		seasonNumber, _ := strconv.Atoi(m[1])
		number, _ := strconv.Atoi(m[2])
		series := b.titled(shows, kindSeries, parts[1], f)
		season := b.node(series, kindSeason, fmt.Sprintf("%s/s%d", series.Key, seasonNumber), seasonName(seasonNumber))
		season.Season = seasonNumber
		n = b.node(season, kindEpisode, fmt.Sprintf("%s/e%d", season.Key, number), fmt.Sprintf("Episode %d", number))
		n.Season, n.Number = seasonNumber, number
	case parts[0] == "Home" && len(parts) == 2:
		kind := kindVideo
		if path.Ext(f.RelPath) != ".strm" {
			kind = kindPhoto
		}
		name := reHomeTail.ReplaceAllString(strings.TrimSuffix(parts[1], path.Ext(parts[1])), "")
		n = b.node(home, kind, "home:"+f.Ref(), name)
	default:
		return
	}
	n.Files = append(n.Files, version{ID: b.lib.id("file:" + f.Ref()), File: f})
}

func seasonName(number int) string {
	if number == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %d", number)
}

// finish sorts everything under n and works out when it was last added to.
func finish(n *node) {
	slices.SortStableFunc(n.Files, func(a, b version) int {
		return cmp.Or(cmp.Compare(b.File.Height, a.File.Height), cmp.Compare(b.File.Size, a.File.Size),
			cmp.Compare(a.File.MessageID, b.File.MessageID))
	})
	for _, v := range n.Files {
		n.Added = later(n.Added, v.File.Date)
	}
	for _, c := range n.Children {
		finish(c)
		n.Added = later(n.Added, c.Added)
	}
	slices.SortStableFunc(n.Children, func(a, b *node) int {
		return cmp.Or(cmp.Compare(seasonOrder(a), seasonOrder(b)), cmp.Compare(a.Number, b.Number),
			cmp.Compare(a.sortName(), b.sortName()), cmp.Compare(a.Key, b.Key))
	})
}

// seasonOrder puts specials after the numbered seasons.
func seasonOrder(n *node) int {
	if n.Kind == kindSeason && n.Season == 0 {
		return 1 << 30
	}
	return n.Season
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
