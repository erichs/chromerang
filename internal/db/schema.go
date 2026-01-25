package db

import "strconv"

// Schema SQL statements
const (
	createEntriesSQL = `
CREATE TABLE IF NOT EXISTS entries (
  id INTEGER PRIMARY KEY,
  url TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  body TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  visit_count INTEGER NOT NULL DEFAULT 1,
  last_visit_ts INTEGER NOT NULL,
  first_visit_ts INTEGER NOT NULL,
  last_index_ts INTEGER NOT NULL,
  has_embedding INTEGER NOT NULL DEFAULT 0
)`

	createFTSSQL = `
CREATE VIRTUAL TABLE IF NOT EXISTS fts_idx USING fts5(
  title,
  body,
  content='entries',
  content_rowid='id',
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

	// Triggers to keep FTS in sync with entries
	createFTSInsertTrigger = `
CREATE TRIGGER IF NOT EXISTS entries_ai AFTER INSERT ON entries BEGIN
  INSERT INTO fts_idx(rowid, title, body) VALUES (new.id, new.title, new.body);
END`

	createFTSDeleteTrigger = `
CREATE TRIGGER IF NOT EXISTS entries_ad AFTER DELETE ON entries BEGIN
  INSERT INTO fts_idx(fts_idx, rowid, title, body) VALUES('delete', old.id, old.title, old.body);
END`

	createFTSUpdateTrigger = `
CREATE TRIGGER IF NOT EXISTS entries_au AFTER UPDATE ON entries BEGIN
  INSERT INTO fts_idx(fts_idx, rowid, title, body) VALUES('delete', old.id, old.title, old.body);
  INSERT INTO fts_idx(rowid, title, body) VALUES (new.id, new.title, new.body);
END`
)

// Migrate initializes the database schema.
func Migrate(db *DB) error {
	statements := []string{
		createEntriesSQL,
		createFTSSQL,
		createStateSQL,
		createFTSInsertTrigger,
		createFTSDeleteTrigger,
		createFTSUpdateTrigger,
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

	if err := ensureStateKey(db, "last_sync_ts", "SELECT COALESCE(MAX(last_visit_ts), 0) FROM entries"); err != nil {
		return err
	}
	if err := ensureStateKey(db, "last_index_ts", "SELECT COALESCE(MAX(last_index_ts), 0) FROM entries"); err != nil {
		return err
	}

	return nil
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
