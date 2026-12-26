package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aryan-mor/kino/internal/kinoapi"
	"github.com/Aryan-mor/kino/internal/kinotest"
)

// run runs a command line against a service and returns what it printed.
func run(t *testing.T, s *kinotest.Service, input, line string) (string, error) {
	t.Helper()
	words := strings.Fields(line)
	var out bytes.Buffer
	a := &app{in: strings.NewReader(input), out: &out, notes: &out}
	err := Commands[words[0]].start(t.Context(), a, s.Env, words[1:])
	return out.String(), err
}

func want(t *testing.T, s *kinotest.Service, input, line string, parts ...string) string {
	t.Helper()
	out, err := run(t, s, input, line)
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	for _, part := range parts {
		if !strings.Contains(out, part) {
			t.Errorf("%s printed no %q:\n%s", line, part, out)
		}
	}
	return out
}

func TestUsers(t *testing.T) {
	s := kinotest.Start(t)
	want(t, s, "first secret\n", "users add sara --admin", "Added sara.")
	want(t, s, "", "users", "sara", "guest", "admin")
	want(t, s, "second secret\r\n", "users password Sara", "Changed")
	if !s.SignsIn(t, "sara", "second secret") {
		t.Error("the new password does not work")
	}
	want(t, s, "", "users remove sara", "Removed sara.")
	if out := want(t, s, "", "users --json"); strings.Contains(out, "sara") || !json.Valid([]byte(out)) {
		t.Errorf("listed %s", out)
	}
	for line, message := range map[string]string{
		"users remove nobody": "no account", "users add x": "at least 4", "users add": "Usage", "users lost sara": "Usage", "users --what": "what",
	} {
		if _, err := run(t, s, "abc\n", line); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v, want %q", line, err, message)
		}
	}
}

func TestLibrary(t *testing.T) {
	s := kinotest.Start(t)
	want(t, s, "", "library", "The Matrix", "Some Show", "1999")
	if out := want(t, s, "", "library some show", "series", "500"); strings.Contains(out, "Matrix") {
		t.Errorf("found %s", out)
	}
	want(t, s, "", "library nothing", "Nothing found.")
}

func TestRequests(t *testing.T) {
	s := kinotest.Start(t)
	want(t, s, "", "request find in", "27205", "Inception")
	want(t, s, "", "request add movie 27205", "Requested.")
	want(t, s, "", "request add series 500 --seasons 2", "Requested.")
	want(t, s, "", "request list", "Inception", "Some Show", "pending", "admin")

	desktop, err := connect(s.Env)
	if err != nil {
		t.Fatal(err)
	}
	if err := desktop.Send(t.Context(), "POST", "/panel/requests/approval", map[string]bool{"required": true}, nil); err != nil {
		t.Fatal(err)
	}
	guest := kinoapi.WithToken(s.URL, s.Token(t, s.Member), kinoapi.Device{})
	if err := guest.Send(t.Context(), "POST", "/api/v1/request", map[string]any{"mediaType": "movie", "mediaId": kinotest.Dune}, nil); err != nil {
		t.Fatal(err)
	}
	want(t, s, "", "request", "waiting", "guest")
	want(t, s, "", "request decline 3", "Declined.")
	want(t, s, "", "request", "declined")
	want(t, s, "", "request approve 3", "Approved.")
	for _, line := range []string{"request decline 1", "request add film 1", "request add movie x", "request add movie 1 --seasons 1", "request approve 99"} {
		if _, err := run(t, s, "", line); err == nil {
			t.Errorf("%s was taken", line)
		}
	}
}

func TestRules(t *testing.T) {
	s := kinotest.Start(t)
	want(t, s, "", "rules", "find_subtitle", "a setting is missing")
	saved := want(t, s, "", "rules --json")
	want(t, s, `{"rules":[]}`, "rules save -", "Saved")
	want(t, s, "", "rules", "Nothing found.")
	want(t, s, saved, "rules save -", "Saved")
	want(t, s, "", "rules reset", "built-in")
	if _, err := run(t, s, "no", "rules save -"); err == nil {
		t.Error("text that is not JSON was taken")
	}
}

func TestWithoutAService(t *testing.T) {
	s := kinotest.Start(t)
	t.Setenv("GATEWAY_LISTEN", "127.0.0.1:1")
	_, err := run(t, s, "", "users")
	if err == nil || !strings.Contains(err.Error(), "does not answer") || strings.Contains(err.Error(), "code=") {
		t.Errorf("no service: %v", err)
	}
	s.Env = filepath.Join(t.TempDir(), ".env")
	if _, err := run(t, s, "", "users"); err == nil || !strings.Contains(err.Error(), "settings file") {
		t.Errorf("no settings file: %v", err)
	}
	want(t, s, "", "users -h", "Usage")
}

func TestNamesCannotSteerTheTerminal(t *testing.T) {
	if got := plain("Film\x1b[2J\r\n"); got != "Film[2J" {
		t.Errorf("printed %q", got)
	}
}
