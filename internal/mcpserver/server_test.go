package mcpserver

import (
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/kinotest"
)

// ask calls a tool over the protocol with a sign-in file, and returns the text of its answer.
type ask func(tool string, args any) (text string, failed bool)

func client(t *testing.T, path string) ask {
	t.Helper()
	server, app := mcp.NewInMemoryTransports()
	running, err := New(path, slog.New(slog.NewTextHandler(io.Discard, nil))).Connect(t.Context(), server, nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), app, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close(); _ = running.Wait() })
	return func(tool string, args any) (string, bool) {
		t.Helper()
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
}

func signedIn(t *testing.T, s *kinotest.Service, u jfapi.User) (ask, string) {
	t.Helper()
	path, token := filepath.Join(t.TempDir(), "mcp.json"), s.Token(t, u)
	if err := (login{URL: s.URL, User: u.Name, Token: token}).save(path); err != nil {
		t.Fatal(err)
	}
	return client(t, path), token
}

// want calls a tool that must work and reads its answer into out.
func (a ask) want(t *testing.T, out any, tool string, args any) {
	t.Helper()
	text, failed := a(tool, args)
	if failed {
		t.Fatalf("%s failed: %s", tool, text)
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		t.Fatalf("%s: %v in %s", tool, err, text)
	}
}

// refuse calls a tool that must fail with a message.
func (a ask) refuse(t *testing.T, message, tool string, args any) {
	t.Helper()
	if text, failed := a(tool, args); !failed || !strings.Contains(text, message) {
		t.Fatalf("%s answered %q (failed: %v), want %q", tool, text, failed, message)
	}
}

type args = map[string]any

func TestLibraryTools(t *testing.T) {
	s := kinotest.Start(t)
	app, _ := signedIn(t, s, s.Member)

	var all, shows searchOut
	app.want(t, &all, "search_library", args{})
	app.want(t, &shows, "search_library", args{"query": "some", "type": "series"})
	if all.Total != 2 || len(shows.Items) != 1 || shows.Items[0].Title != "Some Show" || shows.Items[0].TMDB != "500" {
		t.Fatalf("listed %+v and %+v", all, shows)
	}
	var one showOut
	app.want(t, &one, "show_title", args{"id": shows.Items[0].ID})
	if len(one.Seasons) != 1 || len(one.Seasons[0].Episodes) != 2 {
		t.Errorf("seasons %+v", one.Seasons)
	}
	app.want(t, &shows, "search_library", args{"type": "movie"})
	app.want(t, &one, "show_title", args{"id": shows.Items[0].ID})
	if len(one.Files) != 1 || one.Files[0].Bytes != 10 {
		t.Errorf("files %+v", one.Files)
	}
	app.refuse(t, "type must be one of", "search_library", args{"type": "music"})
	app.refuse(t, "404", "show_title", args{"id": "nothing"})
}

func TestRequestTools(t *testing.T) {
	s := kinotest.Start(t)
	app, _ := signedIn(t, s, s.Member)

	var found findOut
	app.want(t, &found, "find_title", args{"query": "in"})
	if len(found.Items) != 2 || found.Items[0].Standing != "not in the library" || found.Items[1].Type != "series" {
		t.Fatalf("found %+v", found)
	}
	var film, show request
	app.want(t, &film, "request_title", args{"type": "movie", "tmdb_id": kinotest.Inception})
	app.want(t, &show, "request_title", args{"type": "series", "tmdb_id": kinotest.SomeShow, "seasons": []int{2}})
	if film.Title != "Inception" || film.Year != 2010 || film.By != "guest" || len(show.Seasons) != 1 || show.Seasons[0] != 2 {
		t.Errorf("requested %+v and %+v", film, show)
	}
	var list listOut
	app.want(t, &list, "list_requests", args{})
	if list.Total != 2 || list.Items[0].Title != "Some Show" || list.Items[0].State != "pending" || list.Items[0].TMDB != kinotest.SomeShow {
		t.Errorf("listed %+v", list)
	}
	app.refuse(t, "state must be one of", "list_requests", args{"state": "lost"})
	app.refuse(t, "type must be one of", "request_title", args{"type": "tv", "tmdb_id": 1})
}

func TestAdministratorTools(t *testing.T) {
	s := kinotest.Start(t)
	guest, _ := signedIn(t, s, s.Member)
	for tool, in := range map[string]args{"server_status": {}, "list_rules": {}, "reset_rules": {}, "save_rules": {"rules": []any{}}} {
		guest.refuse(t, "only an administrator", tool, in)
	}

	app, _ := signedIn(t, s, s.Admin)
	var status struct{ Version string }
	app.want(t, &status, "server_status", args{})
	if status.Version != "test" {
		t.Errorf("status %+v", status)
	}
	var book struct {
		Rules []any
		Own   bool
	}
	app.want(t, &book, "list_rules", args{})
	first := book.Rules[:1]
	app.want(t, &book, "save_rules", args{"rules": first})
	if len(book.Rules) != 1 || !book.Own {
		t.Errorf("saved %+v", book)
	}
	app.want(t, &book, "reset_rules", args{})
	if len(book.Rules) != 3 || book.Own {
		t.Errorf("reset to %+v", book)
	}
}

func TestSignInProblemsAreExplained(t *testing.T) {
	s := kinotest.Start(t)
	client(t, filepath.Join(t.TempDir(), "none.json")).refuse(t, "kino mcp login", "search_library", args{})

	app, token := signedIn(t, s, s.Member)
	s.Revoke(t, token)
	app.refuse(t, "has ended", "search_library", args{})
	app.refuse(t, "has ended", "list_requests", args{})

	away := filepath.Join(t.TempDir(), "mcp.json")
	if err := (login{URL: "http://127.0.0.1:1", Token: "secret"}).save(away); err != nil {
		t.Fatal(err)
	}
	app = client(t, away)
	app.refuse(t, "does not answer", "search_library", args{})
	if text, _ := app("search_library", args{}); strings.Contains(text, "secret") {
		t.Errorf("the token is in %q", text)
	}
}

func TestSignInWithACode(t *testing.T) {
	s := kinotest.Start(t)
	path := filepath.Join(t.TempDir(), "kino", "mcp.json")
	reader, writer := io.Pipe()
	go func() {
		shown := make([]byte, 400)
		n, _ := reader.Read(shown)
		code := regexp.MustCompile(`\d{6}`).FindString(string(shown[:n]))
		if _, err := s.API.ApproveCode(t.Context(), code, s.Member.ID); err != nil {
			t.Error(err)
		}
		_, _ = io.Copy(io.Discard, reader)
	}()
	if err := signIn(t.Context(), s.URL, path, writer); err != nil {
		t.Fatal(err)
	}
	var all searchOut
	client(t, path).want(t, &all, "search_library", args{})

	l, err := readLogin(path)
	if err != nil || l.User != "guest" {
		t.Fatalf("kept %+v, %v", l, err)
	}
	if err := signOut(t.Context(), path, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := l.client().Get(t.Context(), "/items", nil, nil); err == nil {
		t.Error("the token still works after signing out")
	}
}
