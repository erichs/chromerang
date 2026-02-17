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

	id, err := UpsertEntry(db, "https://example.com", "Example", 3, now, now-100, now, "example com", "example search")
	if err != nil {
		t.Fatalf("UpsertEntry() error = %v", err)
	}
	if id == 0 {
		t.Error("UpsertEntry() returned id = 0")
	}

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
	if entry.VisitCount != 3 {
		t.Errorf("entry.VisitCount = %v, want 3", entry.VisitCount)
	}

	_, err = UpsertEntry(db, "https://example.com", "Example Updated", 4, now+100, now-200, now+100, "example com", "example search")
	if err != nil {
		t.Fatalf("UpsertEntry() second call error = %v", err)
	}

	entry, err = GetEntryByURL(db, "https://example.com")
	if err != nil {
		t.Fatalf("GetEntryByURL() error = %v", err)
	}
	if entry.VisitCount != 4 {
		t.Errorf("entry.VisitCount = %v, want 4", entry.VisitCount)
	}
}

func TestGetEntryByID(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	id, err := UpsertEntry(db, "https://test.com", "Test", 2, now, now, now, "test com", "")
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

func TestDeleteEntries(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := time.Now().Unix()

	id1, _ := UpsertEntry(db, "https://del1.com", "Del1", 1, now, now, now, "del1 com", "")
	id2, _ := UpsertEntry(db, "https://del2.com", "Del2", 1, now, now, now, "del2 com", "")
	_, _ = UpsertEntry(db, "https://keep.com", "Keep", 1, now, now, now, "keep com", "")

	if err := DeleteEntries(db, []int64{id1, id2}); err != nil {
		t.Fatalf("DeleteEntries() error = %v", err)
	}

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

	count, err := CountEntries(db)
	if err != nil {
		t.Fatalf("CountEntries() error = %v", err)
	}
	if count != 0 {
		t.Errorf("CountEntries() = %v, want 0", count)
	}

	UpsertEntry(db, "https://1.com", "1", 1, now, now, now, "1 com", "")
	UpsertEntry(db, "https://2.com", "2", 1, now, now, now, "2 com", "")
	UpsertEntry(db, "https://3.com", "3", 1, now, now, now, "3 com", "")

	count, err = CountEntries(db)
	if err != nil {
		t.Fatalf("CountEntries() error = %v", err)
	}
	if count != 3 {
		t.Errorf("CountEntries() = %v, want 3", count)
	}
}
