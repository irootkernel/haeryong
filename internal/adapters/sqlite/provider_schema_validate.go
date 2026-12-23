package sqlite

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

func (s *Store) validateProviderDeclarations(ctx context.Context) error {
	normalize := func(v string) string { return strings.TrimSuffix(strings.Join(strings.Fields(v), " "), ";") }
	var revision int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&revision); err != nil {
		return err
	}
	for _, m := range regexp.MustCompile(`(?s)CREATE (TABLE|INDEX) ([a-z_]+).*?;`).FindAllStringSubmatch(providerMigration, -1) {
		var actual string
		if e := s.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type=? AND name=?`, strings.ToLower(m[1]), m[2]).Scan(&actual); e != nil {
			return errors.New("missing provider schema declaration")
		}
		expected := m[0]
		if revision >= 32 && m[2] == "provider_attempts" {
			expected = strings.Replace(expected, "reason TEXT NOT NULL DEFAULT '',", "reason TEXT NOT NULL DEFAULT '', "+providerIDColumn+",", 1)
		}
		if normalize(actual) != normalize(expected) {
			return errors.New("changed provider schema declaration")
		}
	}
	return nil
}
