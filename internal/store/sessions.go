package store

import (
	"fmt"
	"time"
)

const sessionTime = "2006-01-02T15:04:05Z"

// AddSession stores a log-in, and forgets the ones that are over.
func (s *Store) AddSession(session, key string, now, ends time.Time) error {
	if _, err := s.db.Exec("DELETE FROM web_sessions WHERE ends_at <= ?", now.UTC().Format(sessionTime)); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if _, err := s.db.Exec("INSERT INTO web_sessions (session_sha256, key_sha256, ends_at) VALUES (?, ?, ?)",
		session, key, ends.UTC().Format(sessionTime)); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// HasSession says if a session that was made with this key is not over.
func (s *Store) HasSession(session, key string, now time.Time) (bool, error) {
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM web_sessions WHERE session_sha256 = ? AND key_sha256 = ? AND ends_at > ?",
		session, key, now.UTC().Format(sessionTime)).Scan(&n); err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	return n == 1, nil
}

// EndSession forgets a log-in.
func (s *Store) EndSession(session string) error {
	if _, err := s.db.Exec("DELETE FROM web_sessions WHERE session_sha256 = ?", session); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}
