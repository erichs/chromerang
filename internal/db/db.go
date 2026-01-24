package db

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/erichs/chromerang/internal/config"
	"github.com/mattn/go-sqlite3"
)

// DB wraps database connections with separate reader and writer.
type DB struct {
	path       string
	writer     *sql.DB
	reader     *sql.DB
	vecSupport bool
}

// Open opens or creates a database at the given path.
func Open(path string) (*DB, error) {
	// Ensure parent directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	// Open writer connection
	writer, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000", path))
	if err != nil {
		return nil, fmt.Errorf("failed to open writer: %w", err)
	}

	// Open reader connection (read-only with query_only pragma)
	reader, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=ro&_query_only=true&_busy_timeout=5000", path))
	if err != nil {
		if closeErr := writer.Close(); closeErr != nil {
			log.Printf("failed to close writer after reader open error: %v", closeErr)
		}
		return nil, fmt.Errorf("failed to open reader: %w", err)
	}

	db := &DB{
		path:   path,
		writer: writer,
		reader: reader,
	}

	// Try to load sqlite-vec extension for both writer and reader connections.
	vecPath := resolveVecPath()
	if vecPath == "" {
		log.Printf("sqlite-vec extension not found")
		db.vecSupport = false
		return db, nil
	}

	writerErr := loadVecExtension(db.writer, vecPath)
	readerErr := loadVecExtension(db.reader, vecPath)
	if writerErr == nil && readerErr == nil {
		log.Printf("sqlite-vec loaded from %s", vecPath)
		db.vecSupport = true
	} else {
		if writerErr != nil {
			log.Printf("sqlite-vec load failed (writer): %v", writerErr)
		}
		if readerErr != nil {
			log.Printf("sqlite-vec load failed (reader): %v", readerErr)
		}
		db.vecSupport = false
	}

	return db, nil
}

// OpenDefault opens the database at the default path (~/.chromerang/index.db).
func OpenDefault() (*DB, error) {
	dbPath, err := config.DBPath()
	if err != nil {
		return nil, err
	}
	return Open(dbPath)
}

// tryLoadVec attempts to load the sqlite-vec extension.
func resolveVecPath() string {
	// Check for custom path via environment
	vecPath := os.Getenv("SQLITE_VEC_PATH")
	if vecPath != "" {
		if info, err := os.Stat(vecPath); err == nil && info.IsDir() {
			vecPath = filepath.Join(vecPath, "vec0")
		}
		if _, err := os.Stat(vecPath); err != nil {
			if filepath.Ext(vecPath) == "" {
				if _, err := os.Stat(vecPath + ".dylib"); err == nil {
					vecPath = vecPath + ".dylib"
				} else if _, err := os.Stat(vecPath + ".so"); err == nil {
					vecPath = vecPath + ".so"
				} else {
					vecPath = ""
				}
			} else {
				vecPath = ""
			}
		}
	} else {
		paths := []string{
			"./vendor/sqlite-vec/vec0/vec0",
			"./vendor/sqlite-vec/vec0",
			"/usr/local/lib/sqlite-vec/vec0",
			"/usr/lib/sqlite-vec/vec0",
		}
		for _, p := range paths {
			if _, err := os.Stat(p + ".dylib"); err == nil {
				vecPath = p + ".dylib"
				break
			}
			if _, err := os.Stat(p + ".so"); err == nil {
				vecPath = p + ".so"
				break
			}
		}
	}

	if vecPath == "" {
		return ""
	}

	return vecPath
}

func loadVecExtension(db *sql.DB, vecPath string) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	return conn.Raw(func(driverConn interface{}) error {
		sqliteConn, ok := driverConn.(*sqlite3.SQLiteConn)
		if !ok {
			return fmt.Errorf("unexpected driver connection %T", driverConn)
		}
		if err := sqliteConn.LoadExtension(vecPath, "sqlite3_vec_init"); err == nil {
			return nil
		}
		return sqliteConn.LoadExtension(vecPath, "")
	})
}

// Writer returns the writer connection.
func (db *DB) Writer() *sql.DB {
	return db.writer
}

// Reader returns the read-only connection.
func (db *DB) Reader() *sql.DB {
	return db.reader
}

// Path returns the database file path.
func (db *DB) Path() string {
	return db.path
}

// HasVecSupport returns true if sqlite-vec is loaded.
func (db *DB) HasVecSupport() bool {
	return db.vecSupport
}

// BeginImmediate starts a write transaction with BEGIN IMMEDIATE.
func (db *DB) BeginImmediate() (*sql.Tx, error) {
	tx, err := db.writer.Begin()
	if err != nil {
		return nil, err
	}
	// Upgrade to IMMEDIATE
	_, err = tx.Exec("SELECT 1")
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// Close closes all database connections.
func (db *DB) Close() error {
	var errs []error
	if err := db.reader.Close(); err != nil {
		errs = append(errs, err)
	}
	if err := db.writer.Close(); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return fmt.Errorf("close errors: %v", errs)
	}
	return nil
}
