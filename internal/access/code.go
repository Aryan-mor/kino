// Package access lets the desktop app reach a running service. The service keeps one secret code.
// An app on the same computer asks for it; an app on another computer gets it from its user.
package access

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const codeBytes = 16

// ErrNoCode means that no service has run with these settings yet.
var ErrNoCode = errors.New("there is no code yet, start Kino first")

func codeFile(envPath string) string { return filepath.Join(filepath.Dir(envPath), "panel.code") }

// Saved returns the code of a service that ran before. It never makes one.
func Saved(envPath string) (string, error) {
	raw, err := os.ReadFile(codeFile(envPath))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNoCode
	}
	if err != nil {
		return "", err
	}
	if code := strings.TrimSpace(string(raw)); valid(code) {
		return code, nil
	}
	return "", ErrNoCode
}

// Code returns the secret kept next to the settings file, and makes one the first time. It stays the
// same after a restart, so an app connected from another computer keeps working.
func Code(envPath string) (string, error) {
	if code, err := Saved(envPath); !errors.Is(err, ErrNoCode) {
		return code, err
	}
	fresh := make([]byte, codeBytes)
	if _, err := rand.Read(fresh); err != nil {
		return "", err
	}
	code := hex.EncodeToString(fresh)
	return code, os.WriteFile(codeFile(envPath), []byte(code+"\n"), 0o600)
}

func valid(code string) bool {
	raw, err := hex.DecodeString(code)
	return err == nil && len(raw) == codeBytes
}
