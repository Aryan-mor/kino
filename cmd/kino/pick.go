package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tguser"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// captionShown is how much of a caption the app gets. It often says which languages a file has.
const captionShown = 200

// fileSearch is the Telegram search, as far as picking a file needs it.
type fileSearch interface {
	Find(ctx context.Context, q tgsearch.Query) ([]tguser.SearchHit, error)
	Take(ctx context.Context, hit tguser.SearchHit) error
}

// fileShelf tells what the library holds. The catalog implements it.
type fileShelf interface {
	HoldsFile(ctx context.Context, docID int64, name string, size int64) (bool, error)
	PickDoc(ctx context.Context, docID int64, tmdb int, folder string) error
}

// picker lets a person pick another file of a film from what is on Telegram, when the one in the
// library is bad. Nothing is removed: the picked file is added beside it.
type picker struct {
	titles *tmdb.Client // nil without a TMDB key
	cat    fileShelf
	search fileSearch // set once the search has started
	// folder is where the library keeps a film, so a picked file is put beside it.
	folder func(ctx context.Context, tmdb int) (string, error)
	log    *slog.Logger

	mu sync.Mutex
	// listed are the files of the last listing of each film. Only these can be copied, so a request
	// cannot name any message an account can read.
	listed map[int]map[string]tguser.SearchHit
}

// Mount adds the routes under prefix, behind guard. Listing is a POST because it can take longer
// than the desktop app waits for a read.
func (p *picker) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST "+prefix+"/movies/{tmdb}/files", guard(p.handleFind))
	mux.HandleFunc("POST "+prefix+"/movies/{tmdb}/take", guard(p.handleTake))
}

type pickView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Caption string `json:"caption"`
	Size    int64  `json:"size"`
	// Quality is the picture size the name says, or "".
	Quality string `json:"quality"`
	// Cam marks a recording of a cinema screen, or a screener.
	Cam bool `json:"cam"`
	// Have is a file the library holds already.
	Have bool `json:"have"`
}

func (p *picker) handleFind(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("tmdb"))
	if err != nil || id <= 0 {
		pickFail(w, http.StatusBadRequest, "bad request")
		return
	}
	items, err := p.find(r.Context(), id)
	if err != nil {
		p.log.Warn("cannot list the files of a film", "tmdb", id, "err", err)
		pickFail(w, http.StatusInternalServerError, err.Error())
		return
	}
	pickAnswer(w, map[string]any{"items": items})
}

// find lists the files of a film, new ones first, then those that are not a cam, then by size.
func (p *picker) find(ctx context.Context, id int) ([]pickView, error) {
	if p.search == nil {
		return nil, tgsearch.ErrNoAccount
	}
	if p.titles == nil {
		return nil, errors.New("this needs a TMDB key")
	}
	title, err := p.titles.Title(ctx, id, false)
	if err != nil {
		return nil, err
	}
	query := tgsearch.Query{TMDB: id, Movie: true}
	describeQuery(&query, title)
	// A person waits, so this goes before the automatic work of the account.
	hits, err := p.search.Find(tguser.Prioritise(ctx), query)
	if err != nil {
		return nil, err
	}
	items, listed := []pickView{}, map[string]tguser.SearchHit{}
	for _, hit := range hits {
		view, err := p.view(ctx, hit)
		if err != nil {
			return nil, err
		}
		listed[view.ID] = hit
		items = append(items, view)
	}
	slices.SortStableFunc(items, func(a, b pickView) int {
		return cmp.Or(falseFirst(a.Have, b.Have), falseFirst(a.Cam, b.Cam), cmp.Compare(b.Size, a.Size))
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.listed == nil {
		p.listed = map[int]map[string]tguser.SearchHit{}
	}
	p.listed[id] = listed
	return items, nil
}

func falseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

func (p *picker) view(ctx context.Context, hit tguser.SearchHit) (pickView, error) {
	have, err := p.cat.HoldsFile(ctx, hit.DocID, hit.Name, hit.Size)
	if err != nil {
		return pickView{}, err
	}
	caption := []rune(strings.TrimSpace(hit.Caption))
	return pickView{
		ID: strconv.FormatInt(hit.ChannelID, 10) + "-" + strconv.Itoa(hit.MessageID),
		// A video can come without a file name.
		Name: cmp.Or(hit.Name, strings.SplitN(string(caption), "\n", 2)[0]), Caption: string(caption[:min(len(caption), captionShown)]), Size: hit.Size,
		Quality: indexqual.Bucket(hit.Name, hit.Caption), Cam: indexqual.IsCAM(hit.Name, hit.Caption), Have: have,
	}, nil
}

func (p *picker) handleTake(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("tmdb"))
	var body struct {
		ID string `json:"id"`
	}
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body) != nil {
		pickFail(w, http.StatusBadRequest, "bad request")
		return
	}
	hit, ok := p.claim(id, body.ID)
	if !ok {
		pickFail(w, http.StatusNotFound, "this file is not listed any more, search again")
		return
	}
	// The copy goes on when the app stops waiting, so it is not half done.
	if err := p.take(context.WithoutCancel(r.Context()), id, hit); err != nil {
		p.release(id, body.ID, hit)
		p.log.Warn("cannot copy a picked file", "tmdb", id, "err", err)
		pickFail(w, http.StatusInternalServerError, err.Error())
		return
	}
	p.log.Info("copied a file a person picked", "tmdb", id, "channel", hit.ChannelID)
	pickAnswer(w, map[string]bool{"ok": true})
}

// claim takes a listed file out of the listing, so two requests do not copy it twice.
func (p *picker) claim(id int, key string) (tguser.SearchHit, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	hit, ok := p.listed[id][key]
	delete(p.listed[id], key)
	return hit, ok
}

// release puts back a file that could not be copied, so it can be tried again.
func (p *picker) release(id int, key string, hit tguser.SearchHit) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listed[id][key] = hit
}

// take notes which film the file is, before the library sees it, and copies it.
func (p *picker) take(ctx context.Context, id int, hit tguser.SearchHit) error {
	if err := p.Keep(ctx, id, hit.DocID); err != nil {
		return err
	}
	return p.search.Take(tguser.Prioritise(ctx), hit)
}

// Keep notes that a document is a file of this film, and in which folder the film is.
func (p *picker) Keep(ctx context.Context, tmdb int, docID int64) error {
	folder, err := p.folder(ctx, tmdb)
	if err != nil {
		return err
	}
	return p.cat.PickDoc(ctx, docID, tmdb, folder)
}

// HoldsFile reports that the library has this file now.
func (p *picker) HoldsFile(ctx context.Context, docID int64, name string, size int64) (bool, error) {
	return p.cat.HoldsFile(ctx, docID, name, size)
}

func pickAnswer(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func pickFail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
