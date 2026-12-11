package storage

import (
	"database/sql"
	"fmt"
)

const applicationID = 0x50454F4E // PEON

// initializeSchema creates the Peony schema only in an empty database.
func initializeSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var id int
	if err := tx.QueryRow(`PRAGMA application_id`).Scan(&id); err != nil {
		return fmt.Errorf("read application ID: %w", err)
	}
	if id == applicationID {
		return nil
	}
	if id != 0 {
		return fmt.Errorf("unsupported database format (application ID %#x)", id)
	}

	var hasSchema bool
	if err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'
	)`).Scan(&hasSchema); err != nil {
		return fmt.Errorf("inspect database: %w", err)
	}
	if hasSchema {
		return fmt.Errorf("unsupported database format; set PEONY_DB_PATH to a new database file")
	}

	if _, err := tx.Exec(schema); err != nil {
		return fmt.Errorf("create Peony schema: %w", err)
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
		return fmt.Errorf("set application ID: %w", err)
	}
	return tx.Commit()
}

const schema = `
	CREATE TABLE thoughts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		content TEXT NOT NULL,
		current_state TEXT NOT NULL CHECK (current_state IN ('captured', 'resting', 'tended', 'evolved', 'archived')),
		tend_counter INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		last_tended_at TEXT,
		eligibility_at TEXT NOT NULL,
		valence INTEGER,
		energy INTEGER
	);

	CREATE TABLE events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		thought_id INTEGER NOT NULL REFERENCES thoughts(id),
		kind TEXT NOT NULL,
		at TEXT NOT NULL,
		previous_state TEXT,
		next_state TEXT,
		note TEXT
	);

	CREATE TABLE app_state (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE INDEX idx_thoughts_state_eligibility ON thoughts(current_state, eligibility_at);
	CREATE INDEX idx_events_thought_id_at ON events(thought_id, at);
`
