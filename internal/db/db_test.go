package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestOpen(t *testing.T) {
	t.Run("creates database file", func(t *testing.T) {
		tmpDir := t.TempDir()
		dbPath := filepath.Join(tmpDir, "test.db")

		db, err := Open(dbPath)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		defer db.Close()

		// Ping to force database file creation (sql.Open is lazy)
		if err := db.Writer().Ping(); err != nil {
			t.Fatalf("Ping() error = %v", err)
		}

		if _, err := os.Stat(dbPath); os.IsNotExist(err) {
			t.Error("Database file was not created")
		}
	})

	t.Run("enables WAL mode", func(t *testing.T) {
		tmpDir := t.TempDir()
		dbPath := filepath.Join(tmpDir, "test.db")

		db, err := Open(dbPath)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		defer db.Close()

		var journalMode string
		err = db.Writer().QueryRow("PRAGMA journal_mode").Scan(&journalMode)
		if err != nil {
			t.Fatalf("Failed to query journal_mode: %v", err)
		}
		if journalMode != "wal" {
			t.Errorf("journal_mode = %v, want wal", journalMode)
		}
	})

	t.Run("provides separate reader connection", func(t *testing.T) {
		tmpDir := t.TempDir()
		dbPath := filepath.Join(tmpDir, "test.db")

		db, err := Open(dbPath)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		defer db.Close()

		reader := db.Reader()
		if reader == nil {
			t.Error("Reader() returned nil")
		}

		writer := db.Writer()
		if writer == nil {
			t.Error("Writer() returned nil")
		}
	})
}

func TestMigrate(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	// Verify tables exist
	tables := []string{"entries", "state"}
	for _, table := range tables {
		var name string
		err := db.Reader().QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
		if err == sql.ErrNoRows {
			t.Errorf("Table %s was not created", table)
		} else if err != nil {
			t.Errorf("Error checking table %s: %v", table, err)
		}
	}

	// Verify FTS table
	var ftsName string
	err = db.Reader().QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='fts_idx'").Scan(&ftsName)
	if err == sql.ErrNoRows {
		t.Error("FTS table fts_idx was not created")
	}
}

func TestBeginImmediate(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	tx, err := db.BeginImmediate()
	if err != nil {
		t.Fatalf("BeginImmediate() error = %v", err)
	}

	_, err = tx.Exec("INSERT INTO state (key, value) VALUES ('test', 'value')")
	if err != nil {
		t.Fatalf("Insert error = %v", err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit error = %v", err)
	}

	// Verify value
	var value string
	err = db.Reader().QueryRow("SELECT value FROM state WHERE key = 'test'").Scan(&value)
	if err != nil {
		t.Fatalf("Select error = %v", err)
	}
	if value != "value" {
		t.Errorf("value = %v, want value", value)
	}
}

func TestPath(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if db.Path() != dbPath {
		t.Errorf("Path() = %v, want %v", db.Path(), dbPath)
	}
}

func TestClose(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	if err := db.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}
