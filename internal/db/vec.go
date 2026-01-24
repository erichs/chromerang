package db

import (
	"fmt"
	"strings"
)

// VecResult represents a vector search result.
type VecResult struct {
	RowID    int64
	Distance float64
}

// UpsertVec inserts or updates a vector embedding.
func UpsertVec(db *DB, entryID int64, embedding []float32) error {
	if !db.HasVecSupport() {
		return nil // No-op if vec not available
	}

	// Convert embedding to string format for sqlite-vec
	vecStr := floatsToVecString(embedding)

	// Delete existing if present, then insert
	_, err := db.Writer().Exec("DELETE FROM vec_idx WHERE rowid = ?", entryID)
	if err != nil {
		return err
	}

	_, err = db.Writer().Exec("INSERT INTO vec_idx(rowid, embedding) VALUES (?, ?)", entryID, vecStr)
	return err
}

// DeleteVec removes a vector embedding.
func DeleteVec(db *DB, entryID int64) error {
	if !db.HasVecSupport() {
		return nil
	}
	_, err := db.Writer().Exec("DELETE FROM vec_idx WHERE rowid = ?", entryID)
	return err
}

// SearchVec performs a vector similarity search.
func SearchVec(db *DB, queryVec []float32, limit int) ([]VecResult, error) {
	if !db.HasVecSupport() {
		return nil, nil
	}

	vecStr := floatsToVecString(queryVec)

	rows, err := db.Reader().Query(`
		SELECT rowid, distance
		FROM vec_idx
		WHERE embedding MATCH ?
		ORDER BY distance
		LIMIT ?`,
		vecStr, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []VecResult
	for rows.Next() {
		var r VecResult
		if err := rows.Scan(&r.RowID, &r.Distance); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// floatsToVecString converts a float32 slice to sqlite-vec format.
func floatsToVecString(v []float32) string {
	parts := make([]string, len(v))
	for i, f := range v {
		parts[i] = fmt.Sprintf("%f", f)
	}
	return "[" + strings.Join(parts, ",") + "]"
}
