package store

import (
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) GetSetting(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get setting %q: %w", key, err)
	}
	return value, true, nil
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("set setting %q: %w", key, err)
	}
	return nil
}

// SetSettingsIfUnset writes both keys in one transaction, guarded on
// firstKey: it writes nothing and reports false if firstKey already has a
// value. Two separate SetSetting calls can't express this — first-run setup
// used to write the admin username and then the password hash, so a failure
// in between left a username with no hash, which makes setup look done while
// no password can ever match: the dashboard locks for good. The guard also
// settles two setup requests racing, where both passed a separate "does an
// admin exist?" check and both wrote.
func (s *Store) SetSettingsIfUnset(firstKey, firstValue, secondKey, secondValue string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("begin settings write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO NOTHING`, firstKey, firstValue)
	if err != nil {
		return false, fmt.Errorf("set setting %q: %w", firstKey, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("set setting %q: %w", firstKey, err)
	}
	if n == 0 {
		return false, nil
	}

	if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, secondKey, secondValue); err != nil {
		return false, fmt.Errorf("set setting %q: %w", secondKey, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit settings write: %w", err)
	}
	return true, nil
}

func (s *Store) DeleteSetting(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE key = ?`, key)
	if err != nil {
		return fmt.Errorf("delete setting %q: %w", key, err)
	}
	return nil
}
