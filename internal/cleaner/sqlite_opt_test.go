package cleaner

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestOptimizeDatabaseShrinksAndPreservesData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "browser_test.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, body TEXT);`); err != nil {
		t.Fatal(err)
	}
	blob := strings.Repeat("X", 4096)
	tx, _ := db.Begin()
	stmt, _ := tx.Prepare(`INSERT INTO items (body) VALUES (?);`)
	for i := 0; i < 200; i++ {
		_, _ = stmt.Exec(blob)
	}
	_ = stmt.Close()
	_ = tx.Commit()
	// Delete 190 rows so pages become fragmented free space
	if _, err := db.Exec(`DELETE FROM items WHERE id > 10;`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	before, after, err := OptimizeDatabase(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OptimizeDatabase failed: %v", err)
	}
	if after >= before {
		t.Fatalf("expected DB to shrink after VACUUM: before=%d after=%d", before, after)
	}

	// Verify remaining 10 rows are intact
	db2, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var cnt int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM items;`).Scan(&cnt); err != nil {
		t.Fatal(err)
	}
	if cnt != 10 {
		t.Fatalf("expected 10 preserved rows, got %d", cnt)
	}
}
