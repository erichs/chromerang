package db

import (
	"database/sql"
	"strconv"
)

// Schema SQL statements
const (
	createEntriesSQL = `
CREATE TABLE IF NOT EXISTS entries (
  id INTEGER PRIMARY KEY,
  url TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  visit_count INTEGER NOT NULL DEFAULT 1,
  last_visit_ts INTEGER NOT NULL,
  first_visit_ts INTEGER NOT NULL,
  last_index_ts INTEGER NOT NULL
)`

	createFTSSQL = `
CREATE VIRTUAL TABLE IF NOT EXISTS fts_idx USING fts5(
  title,
  url,
  url_tokens,
  typed_terms,
  tokenize='unicode61'
)`

	createVecSQL = `
CREATE VIRTUAL TABLE IF NOT EXISTS vec_idx USING vec0(
  embedding float[384]
)`

	createStateSQL = `
CREATE TABLE IF NOT EXISTS state (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
)`

)

// Migrate initializes the database schema.
func Migrate(db *DB) error {
	statements := []string{
		createEntriesSQL,
		createFTSSQL,
		createStateSQL,
	}

	// Add vector table if supported
	if db.HasVecSupport() {
		statements = append(statements, createVecSQL)
	}

	for _, stmt := range statements {
		if _, err := db.Writer().Exec(stmt); err != nil {
			return err
		}
	}

	if err := dropLegacyFTSTriggers(db); err != nil {
		return err
	}

	if err := ensureFTSSchema(db); err != nil {
		return err
	}

	if err := ensureStateKey(db, "last_sync_ts", "SELECT COALESCE(MAX(last_visit_ts), 0) FROM entries"); err != nil {
		return err
	}
	if err := ensureStateKey(db, "last_index_ts", "SELECT COALESCE(MAX(last_index_ts), 0) FROM entries"); err != nil {
		return err
	}

	return nil
}

func dropLegacyFTSTriggers(db *DB) error {
	_, err := db.Writer().Exec(`
		DROP TRIGGER IF EXISTS entries_ai;
		DROP TRIGGER IF EXISTS entries_ad;
		DROP TRIGGER IF EXISTS entries_au;`)
	return err
}

func ensureFTSSchema(db *DB) error {
	rows, err := db.Reader().Query("PRAGMA table_info(fts_idx)")
	if err != nil {
		return err
	}
	defer rows.Close()

	columns := []string{}
	for rows.Next() {
		var cid int
		var name string
		var ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	expected := []string{"title", "url", "url_tokens", "typed_terms"}
	if len(columns) == 0 {
		return nil
	}
	if len(columns) != len(expected) {
		return rebuildFTS(db)
	}
	for i, col := range expected {
		if columns[i] != col {
			return rebuildFTS(db)
		}
	}
	return nil
}

func rebuildFTS(db *DB) error {
	if _, err := db.Writer().Exec("DROP TABLE IF EXISTS fts_idx"); err != nil {
		return err
	}
	_, err := db.Writer().Exec(createFTSSQL)
	return err
}

func ensureStateKey(db *DB, key string, fallbackQuery string) error {
	val, err := GetState(db, key)
	if err != nil {
		return err
	}
	if val != "" {
		return nil
	}

	var fallback int64
	if fallbackQuery != "" {
		if err := db.Writer().QueryRow(fallbackQuery).Scan(&fallback); err != nil {
			return err
		}
	}

	return SetState(db, key, strconv.FormatInt(fallback, 10))
}
