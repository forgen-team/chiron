package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func open(t *testing.T) (*SQLiteStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "chiron.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, path
}

func TestOpenIsOwnerOnly(t *testing.T) {
	_, path := open(t)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("db mode %v, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("data dir mode %v, want 0700", di.Mode().Perm())
	}
}

// A data folder that already existed with wider permissions is narrowed to
// 0700 (the -wal and -shm files beside the database hold the same data).
func TestOpenNarrowsExistingDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
		t.Fatalf("existing data dir mode %v, want 0700", di.Mode().Perm())
	}
}

func TestMigrateAppliesOnceInOrder(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	files := fstest.MapFS{
		"002_b.sql":  {Data: []byte(`ALTER TABLE a ADD COLUMN y TEXT;`)},
		"001_a.sql":  {Data: []byte(`CREATE TABLE a (x TEXT);`)},
		"README.txt": {Data: []byte(`ignored`)},
	}
	for range 2 { // the second run must be a no-op
		if err := st.Migrate(ctx, files); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("schema_migrations rows %d (%v), want 2", n, err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO a (x, y) VALUES ('1', '2')`); err != nil {
		t.Fatalf("columns from both migrations: %v", err)
	}
}

func TestMigrateFailureLeavesNoPartialState(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	bad := fstest.MapFS{"001_bad.sql": {Data: []byte(`CREATE TABLE ok (x TEXT); CREATE TABLE broken (;`)}}
	if err := st.Migrate(ctx, bad); err == nil {
		t.Fatal("a broken migration must fail")
	}
	var n int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'ok'`).Scan(&n)
	if n != 0 {
		t.Fatal("the first statement of a failed migration was kept")
	}
}

func TestMigrateEmptySet(t *testing.T) {
	st, _ := open(t)
	if err := st.Migrate(context.Background(), fstest.MapFS{}); err != nil {
		t.Fatalf("no migrations yet (stage 0): %v", err)
	}
}
