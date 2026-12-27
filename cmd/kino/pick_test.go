package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tguser"
)

type pickedFiles struct{ taken []int }

func (p *pickedFiles) Find(context.Context, tgsearch.Query) ([]tguser.SearchHit, error) {
	return nil, nil
}

func (p *pickedFiles) Take(_ context.Context, hit tguser.SearchHit) error {
	p.taken = append(p.taken, hit.MessageID)
	return nil
}

type pickedDocs struct {
	fileShelf
	folders []string
}

func (p *pickedDocs) PickDoc(_ context.Context, _ int64, _ int, folder string) error {
	p.folders = append(p.folders, folder)
	return nil
}

func TestOnlyAListedFileIsCopied(t *testing.T) {
	search, shelf := &pickedFiles{}, &pickedDocs{}
	picks := &picker{
		cat: shelf, search: search, log: slog.New(slog.DiscardHandler),
		folder: func(context.Context, int) (string, error) { return "Heat (1995) [tmdbid-949]", nil },
		listed: map[int]map[string]tguser.SearchHit{7: {"1-2": {ChannelID: 1, MessageID: 2}}},
	}
	mux := http.NewServeMux()
	picks.Mount(mux, "/panel", func(h http.HandlerFunc) http.HandlerFunc { return h })
	take := func(path, id string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"id":"`+id+`"}`)))
		return w.Code
	}

	for _, refused := range []int{take("/panel/movies/7/take", "1-3"), take("/panel/movies/8/take", "1-2")} {
		if refused != http.StatusNotFound {
			t.Fatalf("a file that was not listed got %d", refused)
		}
	}
	if code := take("/panel/movies/7/take", "1-2"); code != http.StatusOK || len(search.taken) != 1 || search.taken[0] != 2 {
		t.Fatalf("code %d, taken %v", code, search.taken)
	}
	if code := take("/panel/movies/7/take", "1-2"); code != http.StatusNotFound || len(search.taken) != 1 {
		t.Fatalf("the same file was copied again: %d, %v", code, search.taken)
	}
	if len(shelf.folders) != 1 || shelf.folders[0] != "Heat (1995) [tmdbid-949]" {
		t.Fatalf("folders %v", shelf.folders)
	}
}
