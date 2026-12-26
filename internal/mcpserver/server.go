// Package mcpserver lets an AI app use Kino through the Model Context Protocol. It is a client of
// the running service with the token of one user, so it can do what that user can do and no more.
package mcpserver

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Aryan-mor/kino/internal/kinoapi"
	"github.com/Aryan-mor/kino/internal/version"
)

const (
	defaultURL = "http://127.0.0.1:8099"
	usage      = "usage: kino mcp [login [-url ADDRESS] | logout]"
)

const instructions = `Kino is a personal media server. Films and series have two kinds of ids: the id of the library
(search_library, show_title) and the TMDB id (find_title, request_title). Look in the library before you request a title,
and ask the person before you request something or change a rule.`

// Command runs "kino mcp". Without a word after it, it speaks the protocol on standard output, so
// everything for people goes to notes.
func Command(ctx context.Context, args []string, notes io.Writer) error {
	path, err := loginFile()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		log := slog.New(slog.NewTextHandler(notes, &slog.HandlerOptions{Level: slog.LevelWarn}))
		if err := New(path, log).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
			return err
		}
		return nil
	}
	flags := flag.NewFlagSet("mcp "+args[0], flag.ContinueOnError)
	flags.SetOutput(notes)
	address := defaultURL
	if args[0] == "login" {
		flags.StringVar(&address, "url", defaultURL, "address of the service")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch {
	case flags.NArg() > 0:
		return errors.New(usage)
	case args[0] == "login":
		return signIn(ctx, address, path, notes)
	case args[0] == "logout":
		return signOut(ctx, path, notes)
	default:
		return errors.New(usage)
	}
}

// New makes the server. It reads the sign-in from path at every call, so a new sign-in works without
// starting the AI app again.
func New(path string, log *slog.Logger) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "kino", Title: "Kino", Version: version.Version},
		&mcp.ServerOptions{Instructions: instructions, Logger: log})
	t := tools{server: server, login: path}
	t.addLibrary()
	t.addRequests()
	t.addAdmin()
	return server
}

type tools struct {
	server *mcp.Server
	login  string
}

var reads = &mcp.ToolAnnotations{ReadOnlyHint: true}

// changes marks a tool that is not read-only. destructive says that it can take something away.
func changes(destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true}
}

// add registers a tool. An error of run becomes the answer of the tool, so the AI app can explain it.
func add[In, Out any](t tools, tool *mcp.Tool, run func(context.Context, *kinoapi.Client, In) (Out, error)) {
	mcp.AddTool(t.server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var none Out
		l, err := readLogin(t.login)
		if err != nil {
			return nil, none, err
		}
		out, err := run(ctx, l.client(), in)
		if errors.Is(err, kinoapi.ErrSignedOut) {
			err = errEnded
		}
		return nil, out, err
	})
}

func oneOf(name, value string, allowed ...string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return fmt.Errorf("%s must be one of %q", name, allowed)
}
