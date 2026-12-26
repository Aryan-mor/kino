package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"golang.org/x/term"
)

const usersUsage = `Usage:
  kino users                       List the accounts
  kino users add NAME [--admin]    Make an account; it asks for the password
  kino users password NAME         Set a new password
  kino users remove NAME           Remove an account
Add --json to print the answer as JSON.
`

const usersPath = "/panel/users"

type account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Admin    bool   `json:"admin"`
	Devices  int    `json:"devices"`
	LastSeen string `json:"last_seen"`
}

func runUsers(ctx context.Context, a *app, words []string) error {
	if len(words) == 0 || len(words) == 1 && words[0] == "list" {
		return list(ctx, a, usersPath, nil, "NAME\tROLE\tDEVICES\tLAST SEEN", func(u account) []any {
			role := "user"
			if u.Admin {
				role = "admin"
			}
			return []any{u.Name, role, u.Devices, u.LastSeen}
		})
	}
	if len(words) != 2 {
		return errUsage
	}
	name := words[1]
	switch words[0] {
	case "add":
		password, err := a.password()
		if err != nil {
			return err
		}
		return a.post(ctx, usersPath, map[string]any{"name": name, "password": password, "admin": a.admin}, "Added "+name+".")
	case "password":
		id, err := a.userID(ctx, name)
		if err != nil {
			return err
		}
		password, err := a.password()
		if err != nil {
			return err
		}
		return a.post(ctx, usersPath+"/"+id, map[string]any{"password": password}, "Changed the password of "+name+".")
	case "remove":
		id, err := a.userID(ctx, name)
		if err != nil {
			return err
		}
		return a.send(ctx, http.MethodDelete, usersPath+"/"+id, nil, "Removed "+name+".")
	default:
		return errUsage
	}
}

func (a *app) userID(ctx context.Context, name string) (string, error) {
	users, _, err := items[account](ctx, a, usersPath, nil)
	if err != nil {
		return "", err
	}
	for _, u := range users {
		if strings.EqualFold(u.Name, name) {
			return u.ID, nil
		}
	}
	return "", fmt.Errorf("there is no account %q", name)
}

// password asks twice in a terminal and shows nothing. A script gives it as the first line of the
// input. It is never an argument, because other programs can read those.
func (a *app) password() (string, error) {
	if f, ok := a.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		first, err := a.hidden(f, "Password: ")
		if err != nil {
			return "", err
		}
		second, err := a.hidden(f, "The same again: ")
		if err != nil {
			return "", err
		}
		if first != second {
			return "", errors.New("the two passwords are different")
		}
		return first, nil
	}
	line, err := bufio.NewReader(a.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (a *app) hidden(f *os.File, question string) (string, error) {
	fmt.Fprint(a.notes, question)
	raw, err := term.ReadPassword(int(f.Fd()))
	fmt.Fprintln(a.notes)
	return string(raw), err
}
