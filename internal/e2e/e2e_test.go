package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/embed"
)

func TestE2ELocalEmbeddingAndVec(t *testing.T) {
	if os.Getenv("CHROMERANG_E2E") == "" {
		t.Skip("set CHROMERANG_E2E=1 to run e2e test")
	}

	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if modelPath == "" {
		t.Skip("set CHROMERANG_GGML_MODEL=/path/to/model.gguf to run e2e test")
	}
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("model not available: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	embedder, err := embed.New(cfg)
	if err != nil {
		t.Fatalf("embed.New() error = %v", err)
	}
	defer embedder.Close()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "index.db")
	setSQLiteVecPath(t)
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open() error = %v", err)
	}
	defer database.Close()

	if !supportsFTS5(database) {
		t.Skip("FTS5 not available (build with -tags sqlite_fts5)")
	}

	if err := db.Migrate(database); err != nil {
		t.Fatalf("db.Migrate() error = %v", err)
	}

	tableRows, err := database.Reader().Query(`
		SELECT name FROM sqlite_master WHERE type IN ('table', 'view')`)
	if err != nil {
		t.Fatalf("schema query error = %v", err)
	}
	defer tableRows.Close()

	found := map[string]bool{}
	for tableRows.Next() {
		var name string
		if err := tableRows.Scan(&name); err != nil {
			t.Fatalf("schema scan error = %v", err)
		}
		found[name] = true
	}
	if !found["entries"] || !found["state"] || !found["fts_idx"] {
		t.Fatalf("missing expected tables: %v", found)
	}

	if !database.HasVecSupport() {
		t.Skip("sqlite-vec extension not loaded; set SQLITE_VEC_PATH or install vec0 dylib")
	}
	if !found["vec_idx"] {
		t.Fatalf("vec_idx missing even though vec support is enabled")
	}

	now := time.Now().Unix()
	entryID, err := db.UpsertEntry(database, "https://example.com", "Example", 1, now, now, now, "example com", "")
	if err != nil {
		t.Fatalf("db.UpsertEntry() error = %v", err)
	}

	embedding, err := embedder.Embed("local embedding content")
	if err != nil {
		t.Fatalf("embedder.Embed() error = %v", err)
	}

	if err := db.UpsertVec(database, entryID, embedding); err != nil {
		t.Fatalf("db.UpsertVec() error = %v", err)
	}

	results, err := db.SearchVec(database, embedding, 1)
	if err != nil {
		t.Fatalf("db.SearchVec() error = %v", err)
	}
	if len(results) == 0 {
		t.Fatal("db.SearchVec() returned no results")
	}
	if results[0].RowID != entryID {
		t.Fatalf("db.SearchVec() RowID = %d, want %d", results[0].RowID, entryID)
	}
}

func setSQLiteVecPath(t *testing.T) {
	t.Helper()
	if os.Getenv("SQLITE_VEC_PATH") != "" {
		return
	}

	root, ok := findRepoRoot()
	if !ok {
		return
	}

	vecDir := filepath.Join(root, "vendor", "sqlite-vec", "vec0")
	if _, err := os.Stat(vecDir); err == nil {
		_ = os.Setenv("SQLITE_VEC_PATH", vecDir)
	}
}

func findRepoRoot() (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func supportsFTS5(database *db.DB) bool {
	rows, err := database.Reader().Query("PRAGMA compile_options")
	if err != nil {
		return false
	}
	defer rows.Close()

	for rows.Next() {
		var option string
		if err := rows.Scan(&option); err != nil {
			return false
		}
		if option == "ENABLE_FTS5" {
			return true
		}
	}
	return false
}
