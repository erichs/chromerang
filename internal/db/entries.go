package db

import (
	"database/sql"
	"math"
	"sort"
	"time"
)

// Entry represents an indexed page.
type Entry struct {
	ID           int64
	URL          string
	Title        string
	VisitCount   int
	LastVisitTS  int64
	FirstVisitTS int64
	LastIndexTS  int64
}

// GetEntryByURL retrieves an entry by URL.
func GetEntryByURL(db *DB, url string) (*Entry, error) {
	row := db.Reader().QueryRow(`
		SELECT id, url, title, visit_count,
		       last_visit_ts, first_visit_ts, last_index_ts
		FROM entries WHERE url = ?`, url)

	var e Entry
	err := row.Scan(&e.ID, &e.URL, &e.Title,
		&e.VisitCount, &e.LastVisitTS, &e.FirstVisitTS, &e.LastIndexTS)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetEntryByID retrieves an entry by ID.
func GetEntryByID(db *DB, id int64) (*Entry, error) {
	row := db.Reader().QueryRow(`
		SELECT id, url, title, visit_count,
		       last_visit_ts, first_visit_ts, last_index_ts
		FROM entries WHERE id = ?`, id)

	var e Entry
	err := row.Scan(&e.ID, &e.URL, &e.Title,
		&e.VisitCount, &e.LastVisitTS, &e.FirstVisitTS, &e.LastIndexTS)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// UpsertEntry inserts or updates an entry and its FTS row, returning the entry ID.
func UpsertEntry(db *DB, url, title string, visitCount int, lastVisitTS, firstVisitTS, lastIndexTS int64, urlTokens, typedTerms string) (int64, error) {
	tx, err := db.BeginImmediate()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	result, err := tx.Exec(`
		INSERT INTO entries (url, title, visit_count, last_visit_ts, first_visit_ts, last_index_ts)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET
			title = excluded.title,
			visit_count = excluded.visit_count,
			last_visit_ts = excluded.last_visit_ts,
			first_visit_ts = CASE
				WHEN entries.first_visit_ts = 0 THEN excluded.first_visit_ts
				WHEN excluded.first_visit_ts < entries.first_visit_ts THEN excluded.first_visit_ts
				ELSE entries.first_visit_ts
			END,
			last_index_ts = excluded.last_index_ts`,
		url, title, visitCount, lastVisitTS, firstVisitTS, lastIndexTS)
	if err != nil {
		return 0, err
	}

	id, err := result.LastInsertId()
	if err != nil || id == 0 {
		entry, err := GetEntryByURL(db, url)
		if err != nil {
			return 0, err
		}
		if entry != nil {
			id = entry.ID
		}
	}
	if id == 0 {
		return 0, sql.ErrNoRows
	}

	if _, err := tx.Exec(`DELETE FROM fts_idx WHERE rowid = ?`, id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`
		INSERT INTO fts_idx(rowid, title, url, url_tokens, typed_terms)
		VALUES (?, ?, ?, ?, ?)`,
		id, title, url, urlTokens, typedTerms); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return id, nil
}

// UpdateVisitCount updates the visit count and last visit timestamp.
func UpdateVisitCount(db *DB, id int64, count int, lastVisitTS int64) error {
	_, err := db.Writer().Exec(`
		UPDATE entries SET visit_count = ?, last_visit_ts = ? WHERE id = ?`,
		count, lastVisitTS, id)
	return err
}

// GetEntriesForPrune returns entry IDs that should be pruned based on age and frecency.
func GetEntriesForPrune(db *DB, maxAgeDays int, minFrecency, frecencyScale float64) ([]int64, error) {
	now := time.Now()
	cutoffTS := now.Unix() - int64(maxAgeDays*24*3600)

	rows, err := db.Reader().Query(`
		SELECT id, visit_count, last_visit_ts
		FROM entries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		var visitCount int
		var lastVisitTS int64
		if err := rows.Scan(&id, &visitCount, &lastVisitTS); err != nil {
			return nil, err
		}
		if lastVisitTS < cutoffTS {
			ids = append(ids, id)
			continue
		}
		if minFrecency > 0 && frecencyNormalized(visitCount, lastVisitTS, now, frecencyScale) < minFrecency {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// EntryFrecency is a lightweight frecency summary for pruning decisions.
type EntryFrecency struct {
	ID          int64
	Frecency    float64
	LastVisitTS int64
}

// ListEntriesByFrecency returns entries sorted by ascending frecency.
func ListEntriesByFrecency(db *DB, frecencyScale float64) ([]EntryFrecency, error) {
	now := time.Now()
	rows, err := db.Reader().Query(`
		SELECT id, visit_count, last_visit_ts
		FROM entries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []EntryFrecency{}
	for rows.Next() {
		var entry EntryFrecency
		var visitCount int
		if err := rows.Scan(&entry.ID, &visitCount, &entry.LastVisitTS); err != nil {
			return nil, err
		}
		entry.Frecency = frecencyNormalized(visitCount, entry.LastVisitTS, now, frecencyScale)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Frecency == entries[j].Frecency {
			return entries[i].LastVisitTS < entries[j].LastVisitTS
		}
		return entries[i].Frecency < entries[j].Frecency
	})
	return entries, nil
}

func frecencyNormalized(visitCount int, lastVisitTS int64, now time.Time, frecencyScale float64) float64 {
	hoursSinceVisit := float64(now.Unix()-lastVisitTS) / 3600.0
	frecency := math.Log(1+float64(visitCount)) / (1 + math.Log(1+hoursSinceVisit))
	if frecencyScale <= 0 {
		frecencyScale = 1
	}
	return 1.0 - math.Exp(-frecency/frecencyScale)
}

// DeleteEntries removes entries by ID.
func DeleteEntries(db *DB, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}

	tx, err := db.BeginImmediate()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("DELETE FROM entries WHERE id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()

	ftsStmt, err := tx.Prepare("DELETE FROM fts_idx WHERE rowid = ?")
	if err != nil {
		return err
	}
	defer ftsStmt.Close()

	for _, id := range ids {
		if _, err := ftsStmt.Exec(id); err != nil {
			return err
		}
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// CountEntries returns the total number of entries.
func CountEntries(db *DB) (int64, error) {
	var count int64
	err := db.Reader().QueryRow("SELECT COUNT(*) FROM entries").Scan(&count)
	return count, err
}

// GetIndexSize returns the database file size in bytes.
func GetIndexSize(db *DB) (int64, error) {
	var pageCount, pageSize int64
	if err := db.Reader().QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		return 0, err
	}
	if err := db.Reader().QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, err
	}
	return pageCount * pageSize, nil
}
