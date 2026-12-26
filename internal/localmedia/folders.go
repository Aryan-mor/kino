package localmedia

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AddFolder returns dirs with a folder a person typed. The settings file keeps such a list in one
// line, separated by a vertical bar. Folders below exclude are refused.
func AddFolder(dirs []string, raw string, exclude []string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("type the full path of a folder")
	}
	if strings.ContainsAny(raw, "|\"'`\r\n") || strings.Contains(raw, " #") {
		return nil, errors.New("that path has a character the settings file cannot hold: | \" ' ` or a space before #")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, errors.New("that folder does not exist on this computer")
	}
	for _, skip := range exclude {
		if skip != "" && Within(skip, abs) {
			return nil, fmt.Errorf("%s holds the Telegram library or the downloads, which are handled already", skip)
		}
	}
	for _, d := range dirs {
		if sameDir(d, abs) {
			return nil, errors.New("that folder is already in the list")
		}
	}
	return append(append([]string(nil), dirs...), abs), nil
}

// RemoveFolder returns dirs without a folder.
func RemoveFolder(dirs []string, raw string) ([]string, error) {
	var next []string
	for _, d := range dirs {
		if !sameDir(d, raw) {
			next = append(next, d)
		}
	}
	if len(next) == len(dirs) {
		return nil, errors.New("that folder is not in the list")
	}
	return next, nil
}

func sameDir(a, b string) bool {
	x, err1 := filepath.Abs(a)
	y, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	return Within(x, y) && Within(y, x)
}
