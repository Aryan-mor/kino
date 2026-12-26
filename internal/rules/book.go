package rules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/Aryan-mor/kino/internal/media"
)

// The rules are one list in one row, because they are always read and replaced together. Without the
// row the defaults apply, so an empty list means that Kino does nothing by itself.
const schema = `CREATE TABLE IF NOT EXISTS automation_rules (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	rules_json TEXT NOT NULL
)`

// Book is the list of rules in use. A nil Book applies the defaults.
type Book struct {
	db *sql.DB
	mu sync.RWMutex
	// own is nil while the defaults apply.
	own []Rule
}

// Open reads the rules from the user database, which the backup covers.
func Open(ctx context.Context, db *sql.DB) (*Book, error) {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("prepare the rules: %w", err)
	}
	b := &Book{db: db}
	var raw string
	err := db.QueryRowContext(ctx, `SELECT rules_json FROM automation_rules WHERE id=1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the rules: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &b.own); err != nil {
		return nil, fmt.Errorf("read the rules: %w", err)
	}
	return b, nil
}

// List returns the rules in use, and whether somebody made them.
func (b *Book) List() (list []Rule, own bool) {
	if b == nil {
		return Defaults(), false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.own == nil {
		return Defaults(), false
	}
	return slices.Clone(b.own), true
}

// ErrRule is a rule that cannot be saved. The message says why.
var ErrRule = errors.New("this rule cannot be saved")

// Save replaces every rule. Files that are handled already stay as they are.
func (b *Book) Save(ctx context.Context, list []Rule) error {
	list, err := cleanAll(list)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRule, err)
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.db.ExecContext(ctx, `INSERT OR REPLACE INTO automation_rules(id, rules_json) VALUES(1, ?)`, string(raw)); err != nil {
		return err
	}
	b.own = list
	return nil
}

// Reset goes back to the defaults.
func (b *Book) Reset(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.db.ExecContext(ctx, `DELETE FROM automation_rules`); err != nil {
		return err
	}
	b.own = nil
	return nil
}

// Wants reports whether a rule has this done with a file.
func (b *Book) Wants(action Action, f media.File) bool { return len(b.matching(action, f)) > 0 }

// KeepsTrack reports whether a rule has the subtitles in this language taken out of a file. A track
// that does not say its language is always taken. language is a normalized code.
func (b *Book) KeepsTrack(f media.File, language string) bool {
	return slices.ContainsFunc(b.matching(ExtractSubtitles, f), func(r Rule) bool {
		return language == "" || !slices.Contains(r.SkipLanguages, language)
	})
}

func (b *Book) matching(action Action, f media.File) []Rule {
	list, _ := b.List()
	return slices.DeleteFunc(list, func(r Rule) bool { return r.Action != action || !r.When.match(f) })
}
