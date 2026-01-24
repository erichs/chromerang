package db

import (
	"path/filepath"
	"testing"
)

func TestGetSetState(t *testing.T) {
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

	// Get non-existent key
	val, err := GetState(db, "nonexistent")
	if err != nil {
		t.Fatalf("GetState() error = %v", err)
	}
	if val != "" {
		t.Errorf("GetState() = %v, want empty string", val)
	}

	// Set value
	if err := SetState(db, "testkey", "testvalue"); err != nil {
		t.Fatalf("SetState() error = %v", err)
	}

	// Get value
	val, err = GetState(db, "testkey")
	if err != nil {
		t.Fatalf("GetState() error = %v", err)
	}
	if val != "testvalue" {
		t.Errorf("GetState() = %v, want testvalue", val)
	}

	// Update value
	if err := SetState(db, "testkey", "newvalue"); err != nil {
		t.Fatalf("SetState() update error = %v", err)
	}

	val, err = GetState(db, "testkey")
	if err != nil {
		t.Fatalf("GetState() error = %v", err)
	}
	if val != "newvalue" {
		t.Errorf("GetState() = %v, want newvalue", val)
	}
}

func TestLastSyncTS(t *testing.T) {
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

	// Get initial (should be 0)
	ts, err := GetLastSyncTS(db)
	if err != nil {
		t.Fatalf("GetLastSyncTS() error = %v", err)
	}
	if ts != 0 {
		t.Errorf("GetLastSyncTS() = %v, want 0", ts)
	}

	// Set timestamp
	if err := SetLastSyncTS(db, 1234567890); err != nil {
		t.Fatalf("SetLastSyncTS() error = %v", err)
	}

	// Get timestamp
	ts, err = GetLastSyncTS(db)
	if err != nil {
		t.Fatalf("GetLastSyncTS() error = %v", err)
	}
	if ts != 1234567890 {
		t.Errorf("GetLastSyncTS() = %v, want 1234567890", ts)
	}
}

func TestLastIndexTS(t *testing.T) {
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

	// Get initial
	ts, err := GetLastIndexTS(db)
	if err != nil {
		t.Fatalf("GetLastIndexTS() error = %v", err)
	}
	if ts != 0 {
		t.Errorf("GetLastIndexTS() = %v, want 0", ts)
	}

	// Set timestamp
	if err := SetLastIndexTS(db, 9876543210); err != nil {
		t.Fatalf("SetLastIndexTS() error = %v", err)
	}

	// Get timestamp
	ts, err = GetLastIndexTS(db)
	if err != nil {
		t.Fatalf("GetLastIndexTS() error = %v", err)
	}
	if ts != 9876543210 {
		t.Errorf("GetLastIndexTS() = %v, want 9876543210", ts)
	}
}
