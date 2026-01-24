package db

import (
	"path/filepath"
	"testing"
	"time"
)

func setupTestDB(t *testing.T) (*DB, func()) {
	t.Helper()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	if err := Migrate(db); err != nil {
		db.Close()
		t.Fatalf("Migrate() error = %v", err)
	}

	return db, func() { db.Close() }
}

func TestUpsertEntry(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	// Insert new entry
	id, err := UpsertEntry(db, "https://example.com", "Example", "Body text", "hash123", now)
	if err != nil {
		t.Fatalf("UpsertEntry() error = %v", err)
	}
	if id == 0 {
		t.Error("UpsertEntry() returned id = 0")
	}

	// Verify entry
	entry, err := GetEntryByURL(db, "https://example.com")
	if err != nil {
		t.Fatalf("GetEntryByURL() error = %v", err)
	}
	if entry == nil {
		t.Fatal("GetEntryByURL() returned nil")
	}
	if entry.URL != "https://example.com" {
		t.Errorf("entry.URL = %v, want https://example.com", entry.URL)
	}
	if entry.Title != "Example" {
		t.Errorf("entry.Title = %v, want Example", entry.Title)
	}
	if entry.VisitCount != 1 {
		t.Errorf("entry.VisitCount = %v, want 1", entry.VisitCount)
	}

	// Upsert again - should increment visit count
	_, err = UpsertEntry(db, "https://example.com", "Example Updated", "New body", "hash456", now+100)
	if err != nil {
		t.Fatalf("UpsertEntry() second call error = %v", err)
	}

	entry, err = GetEntryByURL(db, "https://example.com")
	if err != nil {
		t.Fatalf("GetEntryByURL() error = %v", err)
	}
	if entry.VisitCount != 2 {
		t.Errorf("entry.VisitCount = %v, want 2", entry.VisitCount)
	}
}

func TestGetEntryByID(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	id, err := UpsertEntry(db, "https://test.com", "Test", "Body", "hash", now)
	if err != nil {
		t.Fatalf("UpsertEntry() error = %v", err)
	}

	entry, err := GetEntryByID(db, id)
	if err != nil {
		t.Fatalf("GetEntryByID() error = %v", err)
	}
	if entry == nil {
		t.Fatal("GetEntryByID() returned nil")
	}
	if entry.ID != id {
		t.Errorf("entry.ID = %v, want %v", entry.ID, id)
	}
}

func TestGetEntryByURL_NotFound(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	entry, err := GetEntryByURL(db, "https://notfound.com")
	if err != nil {
		t.Fatalf("GetEntryByURL() error = %v", err)
	}
	if entry != nil {
		t.Error("GetEntryByURL() should return nil for non-existent URL")
	}
}

func TestSetHasEmbedding(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	id, err := UpsertEntry(db, "https://embed.com", "Embed", "Body", "hash", now)
	if err != nil {
		t.Fatalf("UpsertEntry() error = %v", err)
	}

	// Initially should be false
	entry, _ := GetEntryByID(db, id)
	if entry.HasEmbedding {
		t.Error("Initial HasEmbedding should be false")
	}

	// Set to true
	if err := SetHasEmbedding(db, id, true); err != nil {
		t.Fatalf("SetHasEmbedding() error = %v", err)
	}

	entry, _ = GetEntryByID(db, id)
	if !entry.HasEmbedding {
		t.Error("HasEmbedding should be true after SetHasEmbedding(true)")
	}

	// Set back to false
	if err := SetHasEmbedding(db, id, false); err != nil {
		t.Fatalf("SetHasEmbedding() error = %v", err)
	}

	entry, _ = GetEntryByID(db, id)
	if entry.HasEmbedding {
		t.Error("HasEmbedding should be false after SetHasEmbedding(false)")
	}
}

func TestDeleteEntries(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	// Create entries
	id1, _ := UpsertEntry(db, "https://del1.com", "Del1", "Body", "hash", now)
	id2, _ := UpsertEntry(db, "https://del2.com", "Del2", "Body", "hash", now)
	_, _ = UpsertEntry(db, "https://keep.com", "Keep", "Body", "hash", now)

	// Delete first two
	if err := DeleteEntries(db, []int64{id1, id2}); err != nil {
		t.Fatalf("DeleteEntries() error = %v", err)
	}

	// Verify deletions
	if entry, _ := GetEntryByID(db, id1); entry != nil {
		t.Error("Entry id1 should be deleted")
	}
	if entry, _ := GetEntryByID(db, id2); entry != nil {
		t.Error("Entry id2 should be deleted")
	}
	if entry, _ := GetEntryByURL(db, "https://keep.com"); entry == nil {
		t.Error("Entry 'keep' should still exist")
	}
}

func TestCountEntries(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	// Initially empty
	count, err := CountEntries(db)
	if err != nil {
		t.Fatalf("CountEntries() error = %v", err)
	}
	if count != 0 {
		t.Errorf("CountEntries() = %v, want 0", count)
	}

	// Add entries
	UpsertEntry(db, "https://1.com", "1", "Body", "hash", now)
	UpsertEntry(db, "https://2.com", "2", "Body", "hash", now)
	UpsertEntry(db, "https://3.com", "3", "Body", "hash", now)

	count, err = CountEntries(db)
	if err != nil {
		t.Fatalf("CountEntries() error = %v", err)
	}
	if count != 3 {
		t.Errorf("CountEntries() = %v, want 3", count)
	}
}
