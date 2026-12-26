package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/Aryan-mor/kino/internal/kinoapi"
	"github.com/Aryan-mor/kino/internal/version"
)

const pollEvery = 2 * time.Second

var (
	errNotSignedIn = errors.New(`not signed in to Kino yet: run "kino mcp login" in a terminal`)
	errEnded       = errors.New(`the sign-in to Kino has ended: run "kino mcp login" in a terminal again`)
)

// login is what the sign-in left behind. The file is as good as the account it was approved with.
type login struct {
	URL   string `json:"url"`
	User  string `json:"user"`
	Token string `json:"token"`
}

// loginFile is in the folder of the person, because an MCP client starts the program anywhere.
func loginFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "kino", "mcp.json"), err
}

func readLogin(path string) (login, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return login{}, errNotSignedIn
	}
	var l login
	if err == nil {
		err = json.Unmarshal(raw, &l)
	}
	if err != nil {
		return login{}, fmt.Errorf("read %s: %w", path, err)
	}
	if l.Token == "" {
		return login{}, errNotSignedIn
	}
	return l, nil
}

func (l login) save(path string) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func (l login) client() *kinoapi.Client { return kinoapi.WithToken(l.URL, l.Token, device()) }

func device() kinoapi.Device {
	host, _ := os.Hostname()
	return kinoapi.Device{ID: "kino-mcp-" + host, Name: cmp.Or(host, "computer"), Client: "Kino MCP", Version: version.Version}
}

// signIn shows a Quick Connect code and waits until somebody approves it. The code decides whose
// account it is, so no password is typed here.
func signIn(ctx context.Context, base, path string, out io.Writer) error {
	api := kinoapi.WithToken(base, "", device())
	var kind struct {
		CommitTag string `json:"commitTag"`
	}
	if err := api.Get(ctx, "/api/v1/status", nil, &kind); errors.Is(err, kinoapi.ErrAway) {
		return err
	} else if err != nil || kind.CommitTag != "kino" {
		return fmt.Errorf("the built-in media server of Kino does not run at %s", base)
	}
	var quick struct{ Code, Secret string }
	if err := api.Send(ctx, http.MethodPost, "/quickconnect/initiate", nil, &quick); err != nil {
		return err
	}
	fmt.Fprintf(out, "Your code is %s\nOpen the Kino app, go to Users, type the code under \"Sign in with a code\" and pick the account.\nWaiting...\n", quick.Code)
	if err := approved(ctx, api, quick.Secret); err != nil {
		return err
	}
	var in struct {
		AccessToken string
		User        struct{ Name string }
	}
	body := map[string]string{"Secret": quick.Secret}
	if err := api.Send(ctx, http.MethodPost, "/users/authenticatewithquickconnect", body, &in); err != nil {
		return err
	}
	if err := (login{URL: base, User: in.User.Name, Token: in.AccessToken}).save(path); err != nil {
		return fmt.Errorf("keep the sign-in: %w", err)
	}
	fmt.Fprintf(out, "Signed in as %s. The sign-in is kept in %s\n", in.User.Name, path)
	return nil
}

func approved(ctx context.Context, api *kinoapi.Client, secret string) error {
	for {
		var state struct{ Authenticated bool }
		if err := api.Get(ctx, "/quickconnect/connect", url.Values{"secret": {secret}}, &state); err != nil {
			return err
		}
		if state.Authenticated {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

// signOut ends the sign-in at the service too. A service that does not know it any more is fine.
func signOut(ctx context.Context, path string, out io.Writer) error {
	l, err := readLogin(path)
	if err != nil {
		return err
	}
	if err := l.client().Send(ctx, http.MethodPost, "/sessions/logout", nil, nil); err != nil && !errors.Is(err, kinoapi.ErrSignedOut) {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	fmt.Fprintln(out, "Signed out.")
	return nil
}
