package mcpserver

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Aryan-mor/kino/internal/kinoapi"
	"github.com/Aryan-mor/kino/internal/rules"
)

const rulesPath = "/kino/rules"

type nothing struct{}

type saveRulesIn struct {
	Rules []rules.Rule `json:"rules" jsonschema:"the whole new list of rules, in the form list_rules returns; an empty list turns all of them off"`
}

// addAdmin adds what only an administrator may use. The service refuses everybody else.
func (t tools) addAdmin() {
	add(t, &mcp.Tool{
		Name:        "server_status",
		Description: "Show how the server is: version, size of the library, requests, disk cache and the Telegram bots. For administrators.",
		Annotations: reads,
	}, func(ctx context.Context, api *kinoapi.Client, _ nothing) (any, error) {
		return read(ctx, api, "/kino/status")
	})
	add(t, &mcp.Tool{
		Name: "list_rules",
		Description: "List the rules for what Kino does with files by itself, and the actions a rule can have. own is false while the " +
			"built-in rules apply. An action that is not ready lacks a setting, so its rules have no effect. For administrators.",
		Annotations: reads,
	}, func(ctx context.Context, api *kinoapi.Client, _ nothing) (any, error) {
		return read(ctx, api, rulesPath)
	})
	add(t, &mcp.Tool{
		Name:        "save_rules",
		Description: "Replace the whole list of rules. Read it with list_rules first and send back every rule that stays. For administrators.",
		Annotations: changes(true),
	}, func(ctx context.Context, api *kinoapi.Client, in saveRulesIn) (any, error) {
		return send(ctx, api, http.MethodPost, rulesPath, in)
	})
	add(t, &mcp.Tool{
		Name:        "reset_rules",
		Description: "Forget the changed rules and use the built-in ones again. For administrators.",
		Annotations: changes(true),
	}, func(ctx context.Context, api *kinoapi.Client, _ nothing) (any, error) {
		return send(ctx, api, http.MethodDelete, rulesPath, nil)
	})
}

// read passes an answer on as it is.
func read(ctx context.Context, api *kinoapi.Client, path string) (any, error) {
	var out map[string]any
	err := api.Get(ctx, path, nil, &out)
	return out, err
}

func send(ctx context.Context, api *kinoapi.Client, method, path string, body any) (any, error) {
	var out map[string]any
	err := api.Send(ctx, method, path, body, &out)
	return out, err
}
