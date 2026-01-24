package db

import (
	"database/sql"
	"strconv"
)

// GetState retrieves a state value by key.
func GetState(db *DB, key string) (string, error) {
	var value string
	err := db.Reader().QueryRow("SELECT value FROM state WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// SetState sets a state value.
func SetState(db *DB, key, value string) error {
	_, err := db.Writer().Exec(`
		INSERT INTO state (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value)
	return err
}

// GetLastSyncTS retrieves the last sync timestamp.
func GetLastSyncTS(db *DB) (int64, error) {
	val, err := GetState(db, "last_sync_ts")
	if err != nil {
		return 0, err
	}
	if val == "" {
		return 0, nil
	}
	return strconv.ParseInt(val, 10, 64)
}

// SetLastSyncTS sets the last sync timestamp.
func SetLastSyncTS(db *DB, ts int64) error {
	return SetState(db, "last_sync_ts", strconv.FormatInt(ts, 10))
}

// GetLastIndexTS retrieves the last index timestamp.
func GetLastIndexTS(db *DB) (int64, error) {
	val, err := GetState(db, "last_index_ts")
	if err != nil {
		return 0, err
	}
	if val == "" {
		return 0, nil
	}
	return strconv.ParseInt(val, 10, 64)
}

// SetLastIndexTS sets the last index timestamp.
func SetLastIndexTS(db *DB, ts int64) error {
	return SetState(db, "last_index_ts", strconv.FormatInt(ts, 10))
}
