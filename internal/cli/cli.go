// Package cli has the commands that manage a running Kino from the terminal. They call the settings
// API, as the desktop app does, with the code that is kept next to the settings file.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/Aryan-mor/kino/internal/access"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/kinoapi"
)

// Command is one word after "kino", such as users.
type Command struct {
	usage string
	run   func(context.Context, *app, []string) error
}

// Commands are the words this package knows.
var Commands = map[string]Command{
	"users":   {usersUsage, runUsers},
	"library": {libraryUsage, runLibrary},
	"request": {requestUsage, runRequest},
	"rules":   {rulesUsage, runRules},
}

// app is one run of a command.
type app struct {
	api *kinoapi.Client
	in  io.Reader
	out io.Writer
	// notes gets what is not the answer, such as a question.
	notes io.Writer

	json    bool
	admin   bool
	seasons string
}

// errUsage asks for the help text of the command.
var errUsage = errors.New("usage")

// Run runs the command for the service that uses the settings file envPath.
func (c Command) Run(ctx context.Context, envPath string, args []string) error {
	a := &app{in: os.Stdin, out: os.Stdout, notes: os.Stderr}
	return c.start(ctx, a, envPath, args)
}

func (c Command) start(ctx context.Context, a *app, envPath string, args []string) error {
	words, err := a.parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(a.out, c.usage)
		return nil
	}
	if err != nil {
		return err
	}
	if a.api, err = connect(envPath); err != nil {
		return err
	}
	err = c.run(ctx, a, words)
	var refused *kinoapi.Error
	switch {
	case errors.Is(err, errUsage):
		return errors.New(strings.TrimSpace(c.usage))
	case errors.As(err, &refused) && refused.Message == "404 page not found":
		return errors.New("this needs the built-in media server of Kino, and this Kino uses another Jellyfin")
	default:
		return err
	}
}

// parse takes options from anywhere between the words. The flag package stops at the first word.
func (a *app) parse(args []string) (words []string, err error) {
	flags := flag.NewFlagSet("kino", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&a.json, "json", false, "")
	flags.BoolVar(&a.admin, "admin", false, "")
	flags.StringVar(&a.seasons, "seasons", "", "")
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return words, nil
		}
		words, args = append(words, flags.Arg(0)), flags.Args()[1:]
	}
}

func connect(envPath string) (*kinoapi.Client, error) {
	if _, err := os.Stat(envPath); err != nil {
		return nil, fmt.Errorf("there is no settings file at %s, name the one of your Kino with -env FILE", envPath)
	}
	// Other settings may be wrong. Only the port matters here, and without it another Kino on this
	// computer could answer.
	cfg, err := config.Load(envPath)
	if cfg.GatewayListen == "" {
		return nil, err
	}
	code, err := access.Saved(envPath)
	if err != nil {
		return nil, err
	}
	return kinoapi.WithCode(cfg.LoopbackURL(), code), nil
}

// print writes an answer as JSON.
func (a *app) print(answer json.RawMessage) error {
	out := json.NewEncoder(a.out)
	out.SetIndent("", "  ")
	return out.Encode(answer)
}

// send changes something and then says so.
func (a *app) send(ctx context.Context, method, path string, body any, done string) error {
	var answer json.RawMessage
	if err := a.api.Send(ctx, method, path, body, &answer); err != nil {
		return err
	}
	if a.json {
		return a.print(answer)
	}
	_, err := fmt.Fprintln(a.out, plain(done))
	return err
}

func (a *app) post(ctx context.Context, path string, body any, done string) error {
	return a.send(ctx, http.MethodPost, path, body, done)
}

// items reads the list a path answers with.
func items[T any](ctx context.Context, a *app, path string, query url.Values) ([]T, json.RawMessage, error) {
	var answer json.RawMessage
	if err := a.api.Get(ctx, path, query, &answer); err != nil {
		return nil, nil, err
	}
	var body struct {
		Items []T `json:"items"`
	}
	return body.Items, answer, json.Unmarshal(answer, &body)
}

// list shows the list a path answers with, one row for each item.
func list[T any](ctx context.Context, a *app, path string, query url.Values, header string, row func(T) []any) error {
	found, answer, err := items[T](ctx, a, path, query)
	if err != nil {
		return err
	}
	if a.json {
		return a.print(answer)
	}
	rows := make([][]any, 0, len(found))
	for _, item := range found {
		rows = append(rows, row(item))
	}
	return a.table(header, rows)
}

func (a *app) table(header string, rows [][]any) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(a.out, "Nothing found.")
		return err
	}
	w := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, header)
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = plain(fmt.Sprint(cell))
		}
		fmt.Fprintln(w, strings.Join(cells, "\t"))
	}
	return w.Flush()
}

// plain drops control characters. Names come from files other people sent, and a terminal would obey
// what is hidden in them.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func kindOf(series bool) string {
	if series {
		return "series"
	}
	return "movie"
}

// orBlank leaves an unknown number out of a table.
func orBlank(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}
