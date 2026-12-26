// Package kinoapi calls a running Kino over HTTP, for the commands of the terminal and for the MCP
// server. Both only do what the service allows them.
package kinoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	timeout = 60 * time.Second
	maxBody = 32 << 20
)

var (
	// ErrAway means that nothing answers at the address.
	ErrAway = errors.New("Kino does not answer")
	// ErrSignedOut means that the service does not know the token, or not any more.
	ErrSignedOut = errors.New("the sign-in has ended")
)

// Error is a request the service refused.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Client calls one service.
type Client struct {
	base   string
	sign   func(*http.Request)
	client *http.Client
}

func newClient(base string, sign func(*http.Request)) *Client {
	// A redirect could take the token to another server. Kino's API has none.
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: strings.TrimRight(base, "/"), sign: sign, client: &http.Client{Timeout: timeout, CheckRedirect: stay}}
}

// WithToken calls as the user a token belongs to. The token may be empty before signing in.
func WithToken(base, token string, d Device) *Client {
	header := fmt.Sprintf("MediaBrowser Client=%q, Device=%q, DeviceId=%q, Version=%q", d.Client, url.PathEscape(d.Name), url.PathEscape(d.ID), d.Version)
	if token != "" {
		header += fmt.Sprintf(", Token=%q", token)
	}
	return newClient(base, func(r *http.Request) { r.Header.Set("Authorization", header) })
}

// Device is what the service lists a sign-in as.
type Device struct{ ID, Name, Client, Version string }

// WithCode calls the settings API, as the desktop app does.
func WithCode(base, code string) *Client {
	return newClient(base, func(r *http.Request) {
		q := r.URL.Query()
		q.Set("code", code)
		r.URL.RawQuery = q.Encode()
	})
}

// Get reads an answer into out.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	return c.call(ctx, http.MethodGet, path+"?"+query.Encode(), nil, out)
}

// Send sends body as JSON. Either of body and out may be nil.
func (c *Client) Send(ctx context.Context, method, path string, body, out any) error {
	return c.call(ctx, method, path, body, out)
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	r, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("%s is not an address", c.base)
	}
	r.Header.Set("Content-Type", "application/json")
	c.sign(r)
	res, err := c.client.Do(r)
	if err != nil {
		// The error of net/http holds the whole address, and with it the code.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return fmt.Errorf("%w at %s: %w", ErrAway, c.base, err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%w at %s: %w", ErrAway, c.base, err)
	}
	if res.StatusCode == http.StatusUnauthorized {
		return ErrSignedOut
	}
	if res.StatusCode >= http.StatusMultipleChoices {
		return &Error{Status: res.StatusCode, Message: reason(res.StatusCode, answer)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("the answer of %s is not from Kino", c.base)
	}
	return nil
}

// reason finds the message of a refusal. The parts of the service put it in different places.
func reason(status int, answer []byte) string {
	var body struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	text := strings.TrimSpace(string(answer))
	if json.Unmarshal(answer, &body) == nil {
		text = body.Error + body.Message
	}
	if text == "" || len(text) > 300 || strings.HasPrefix(text, "<") {
		return fmt.Sprintf("Kino answered %d %s", status, http.StatusText(status))
	}
	return text
}
