package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// DefaultDBPath returns the default filesystem location for Peony's SQLite database.
func DefaultDBPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "peony", "peony.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("getting user home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "peony", "peony.db"), nil
}

// ResolveDBPath returns the database path from PEONY_DB_PATH if set, otherwise DefaultDBPath.
func ResolveDBPath() (string, error) {
	p := os.Getenv("PEONY_DB_PATH")
	if p != "" {
		return p, nil
	}
	return DefaultDBPath()
}

// Open opens a Peony database or initializes a new one at dbPath.
func Open(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("open: empty db path")
	}

	dbPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open: resolve db path: %w", err)
	}
	err = os.MkdirAll(filepath.Dir(dbPath), 0o700)
	if err != nil {
		return nil, fmt.Errorf("open: create db dir: %w", err)
	}

	if err := ensureDatabaseFile(dbPath); err != nil {
		return nil, err
	}

	path := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	dsn := url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate",
	}

	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open: sql open: %w", err)
	}

	err = db.Ping()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open: ping: %w", err)
	}

	err = initializeSchema(db)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open: initialize schema: %w", err)
	}

	return db, nil
}

func ensureDatabaseFile(path string) error {
	// Closing a separate descriptor on an existing SQLite file can drop
	// another connection's POSIX locks. Inspect it without opening it.
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		staged, stageErr := os.CreateTemp(filepath.Dir(path), ".peony-db-*")
		if stageErr != nil {
			return fmt.Errorf("open: prepare private database: %w", stageErr)
		}
		defer os.Remove(staged.Name())
		if err := staged.Close(); err != nil {
			return fmt.Errorf("open: close staged database: %w", err)
		}
		// Publish the closed, private file without replacing a database a
		// concurrent opener may already have created.
		if err := os.Link(staged.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("open: publish private database: %w", err)
		}
		info, err = os.Stat(path)
	}
	if err != nil {
		return fmt.Errorf("open: stat db file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("open: database path is not a regular file")
	}
	return nil
}

// OpenDefault opens Peony's configured local store and returns a close function.
func OpenDefault() (*Store, func(), error) {
	dbPath, err := ResolveDBPath()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve db path: %w", err)
	}

	db, err := Open(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open db: %w", err)
	}

	st, err := New(db)
	if err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("new store: %w", err)
	}

	return st, func() {
		_ = db.Close()
	}, nil
}
