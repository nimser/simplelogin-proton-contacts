// Package store keeps the mapping between SimpleLogin contacts and the Proton
// contact cards written for them, so a sync only touches what changed.
package store

import (
	"context"
	"database/sql"
	"errors"

	_ "modernc.org/sqlite"
)

type Card struct {
	SLContactID  int64
	Alias        string
	ContactEmail string
	ReverseAlias string
	ProtonID     string
	Fingerprint  string
}

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS card (
			sl_contact_id INTEGER PRIMARY KEY,
			alias         TEXT NOT NULL,
			contact_email TEXT NOT NULL,
			reverse_alias TEXT NOT NULL,
			proton_id     TEXT NOT NULL,
			fingerprint   TEXT NOT NULL,
			updated_at    INTEGER NOT NULL DEFAULT (unixepoch())
		);
		CREATE INDEX IF NOT EXISTS card_contact_email ON card (contact_email);
	`); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Get(ctx context.Context, slContactID int64) (Card, bool, error) {
	var c Card
	err := s.db.QueryRowContext(ctx,
		`SELECT sl_contact_id, alias, contact_email, reverse_alias, proton_id, fingerprint
		   FROM card WHERE sl_contact_id = ?`, slContactID).
		Scan(&c.SLContactID, &c.Alias, &c.ContactEmail, &c.ReverseAlias, &c.ProtonID, &c.Fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return Card{}, false, nil
	}
	return c, err == nil, err
}

func (s *Store) Put(ctx context.Context, c Card) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO card (sl_contact_id, alias, contact_email, reverse_alias, proton_id, fingerprint, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, unixepoch())
		 ON CONFLICT (sl_contact_id) DO UPDATE SET
			alias = excluded.alias,
			contact_email = excluded.contact_email,
			reverse_alias = excluded.reverse_alias,
			proton_id = excluded.proton_id,
			fingerprint = excluded.fingerprint,
			updated_at = excluded.updated_at`,
		c.SLContactID, c.Alias, c.ContactEmail, c.ReverseAlias, c.ProtonID, c.Fingerprint)
	return err
}

// All returns every known card, keyed by SimpleLogin contact id.
func (s *Store) All(ctx context.Context) (map[int64]Card, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT sl_contact_id, alias, contact_email, reverse_alias, proton_id, fingerprint FROM card`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[int64]Card{}
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.SLContactID, &c.Alias, &c.ContactEmail, &c.ReverseAlias, &c.ProtonID, &c.Fingerprint); err != nil {
			return nil, err
		}
		out[c.SLContactID] = c
	}
	return out, rows.Err()
}

func (s *Store) Delete(ctx context.Context, slContactID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM card WHERE sl_contact_id = ?`, slContactID)
	return err
}
