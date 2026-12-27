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
	DocPublished(ctx context.Context, docID int64) (bool, error)
	CopiedFile(ctx context.Context, name string, size int64) (bool, error)
	KeepDoc(ctx context.Context, docID int64) error
}

// picker lets a person pick another file of a film from what is on Telegram, when the one in the
// library is bad. Nothing is removed: the picked file is added beside it.
type picker struct {
	titles *tmdb.Client // nil without a TMDB key
	cat    fileShelf
	search fileSearch // set once the search has started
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
	have, err := p.cat.DocPublished(ctx, hit.DocID)
	if err == nil && !have && hit.Name != "" {
		have, err = p.cat.CopiedFile(ctx, hit.Name, hit.Size)
	}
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
	p.mu.Lock()
	hit, ok := p.listed[id][body.ID]
	p.mu.Unlock()
	if !ok {
		pickFail(w, http.StatusNotFound, "this file is not listed any more, search again")
		return
	}
	// A picked file stays, whatever sizes and countries the library keeps.
	if err := p.cat.KeepDoc(r.Context(), hit.DocID); err != nil {
		pickFail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The copy goes on when the app stops waiting, so it is not half done.
	if err := p.search.Take(tguser.Prioritise(context.WithoutCancel(r.Context())), hit); err != nil {
		p.log.Warn("cannot copy a picked file", "tmdb", id, "err", err)
		pickFail(w, http.StatusInternalServerError, err.Error())
		return
	}
	p.log.Info("copied a file a person picked", "tmdb", id, "channel", hit.ChannelID)
	pickAnswer(w, map[string]bool{"ok": true})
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
