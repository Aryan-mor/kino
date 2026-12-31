package jfapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
)

// ErrLoginFile means the file with the first password cannot be used as it is.
var ErrLoginFile = errors.New("the password file cannot be used")

// FirstLogin is the account made on the first start. The apps show it as long as its file is
// there, and a new password replaces the one in the file.
type FirstLogin struct {
	file string

	mu    sync.Mutex
	login Login
}

// NewFirstLogin holds a login that is kept in file.
func NewFirstLogin(file string, login Login) *FirstLogin {
	return &FirstLogin{file: file, login: login}
}

// Get returns the login. It is empty once the file or the account is gone.
func (f *FirstLogin) Get() Login {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.login
}

// Owner is the account that what is done in the desktop app belongs to: the first login, or else
// the first administrator. It is empty when there is neither.
func Owner(users []User, login string) User {
	var first User
	for _, u := range users {
		if u.Name == login {
			return u
		}
		if u.Admin && first.ID == "" {
			first = u
		}
	}
	return first
}

// forget removes the login, also from the disk, when it is the one of this user.
func (f *FirstLogin) forget(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.EqualFold(f.login.User, name) {
		return nil
	}
	f.login = Login{}
	if err := os.Remove(f.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// An editor can hold the file. Its old password must not come back on the next start.
		return errors.Join(err, os.WriteFile(f.file, []byte("{}"), 0o600))
	}
	return nil
}

// replace keeps the new password of this user, when it is the login that is shown.
func (f *FirstLogin) replace(name, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.EqualFold(f.login.User, name) {
		return nil
	}
	if _, err := os.Stat(f.file); errors.Is(err, fs.ErrNotExist) {
		// Someone removed the file to keep the password off the disk.
		f.login = Login{}
		return nil
	}
	f.login.Password = password
	if err := f.login.write(f.file); err != nil {
		// The next start would take the old password over again.
		return errors.Join(err, os.Remove(f.file))
	}
	return nil
}

func (l Login) write(file string) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, raw, 0o600)
}

// adoptLogin makes the password in file the one of its account, so a person can change it there. The
// login is empty without a file.
func adoptLogin(ctx context.Context, store *Store, file string) (Login, error) {
	login, err := readLogin(file)
	if err != nil || login == (Login{}) {
		return Login{}, err
	}
	// Setting the same password again would sign every device out.
	user, err := store.CheckPassword(ctx, login.User, login.Password)
	if errors.Is(err, ErrBadLogin) {
		user, err = setLogin(ctx, store, login)
	}
	if err != nil {
		return Login{}, err
	}
	return Login{User: user.Name, Password: login.Password}, nil
}

func setLogin(ctx context.Context, store *Store, login Login) (User, error) {
	if err := checkLength(login.Password); err != nil {
		return User{}, fmt.Errorf("%w: %w", ErrLoginFile, err)
	}
	users, err := store.Users(ctx)
	if err != nil {
		return User{}, err
	}
	name := strings.TrimSpace(login.User)
	for _, u := range users {
		if strings.EqualFold(u.Name, name) {
			return u, store.SetPassword(ctx, u.ID, login.Password)
		}
	}
	return User{}, fmt.Errorf("%w: there is no user %q", ErrLoginFile, name)
}

func readLogin(file string) (Login, error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Login{}, nil
	}
	if err != nil {
		return Login{}, err
	}
	var login Login
	// Some editors put a byte order mark first.
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &login); err != nil {
		return Login{}, fmt.Errorf("%w: %w", ErrLoginFile, err)
	}
	return login, nil
}
