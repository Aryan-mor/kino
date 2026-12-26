package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/Aryan-mor/kino/internal/rules"
)

const rulesUsage = `Usage:
  kino rules              List the rules
  kino rules save FILE    Replace the whole list with the one in FILE, or in the input for "-"
  kino rules reset        Use the built-in rules again
FILE has the form that "kino rules --json" prints.
`

const rulesPath = "/panel/rules"

func runRules(ctx context.Context, a *app, words []string) error {
	switch {
	case len(words) == 0, len(words) == 1 && words[0] == "list":
		return a.listRules(ctx)
	case len(words) == 2 && words[0] == "save":
		body, err := a.readRules(words[1])
		if err != nil {
			return err
		}
		return a.post(ctx, rulesPath, body, "Saved the rules.")
	case len(words) == 1 && words[0] == "reset":
		return a.send(ctx, http.MethodDelete, rulesPath, nil, "The built-in rules apply again.")
	default:
		return errUsage
	}
}

func (a *app) readRules(path string) (json.RawMessage, error) {
	read := func() ([]byte, error) { return os.ReadFile(path) }
	if path == "-" {
		read = func() ([]byte, error) { return io.ReadAll(a.in) }
	}
	raw, err := read()
	if err != nil {
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("%s is not JSON", path)
	}
	return raw, nil
}

func (a *app) listRules(ctx context.Context) error {
	var answer json.RawMessage
	if err := a.api.Get(ctx, rulesPath, nil, &answer); err != nil {
		return err
	}
	if a.json {
		return a.print(answer)
	}
	var body struct {
		Rules   []rules.Rule `json:"rules"`
		Actions []struct {
			ID    rules.Action `json:"id"`
			Ready bool         `json:"ready"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(answer, &body); err != nil {
		return err
	}
	ready := map[rules.Action]bool{}
	for _, action := range body.Actions {
		ready[action.ID] = action.Ready
	}
	rows := [][]any{}
	for _, r := range body.Rules {
		note := ""
		if !ready[r.Action] {
			note = "a setting is missing"
		}
		rows = append(rows, []any{
			r.Event, cmp.Or(r.When.Titles, "all"), cmp.Or(strings.Join(r.When.Qualities, ","), "all"), r.Action,
			strings.Join(r.SkipLanguages, ","), note,
		})
	}
	return a.table("WHEN\tTITLES\tQUALITIES\tACTION\tSKIPS LANGUAGES\tNOTE", rows)
}
