package objects

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"solvanta/backend/internal/store"
)

func TestMemoryStoreRoundTripAndTenantIsolation(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	if err := m.Put(ctx, "SCH-001", "SCAN-1", "image/png", []byte("one")); err != nil {
		t.Fatal(err)
	}
	ct, data, ok, err := m.Get(ctx, "SCH-001", "SCAN-1")
	if err != nil || !ok || ct != "image/png" || string(data) != "one" {
		t.Fatalf("get = %q %q %v %v", ct, data, ok, err)
	}
	if _, _, ok, _ := m.Get(ctx, "SCH-002", "SCAN-1"); ok {
		t.Fatal("memory store leaked across tenants")
	}
	if err := m.DeleteSchool(ctx, "SCH-001"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := m.Get(ctx, "SCH-001", "SCAN-1"); ok {
		t.Fatal("DeleteSchool left the object")
	}
}

func TestFSStoreRoundTripAndTraversalGuard(t *testing.T) {
	root := t.TempDir()
	f := NewFS(root)
	ctx := context.Background()
	if err := f.Put(ctx, "SCH-001", "SCAN-1#original", "image/jpeg", []byte("raw")); err != nil {
		t.Fatal(err)
	}
	ct, data, ok, err := f.Get(ctx, "SCH-001", "SCAN-1#original")
	if err != nil || !ok || ct != "image/jpeg" || string(data) != "raw" {
		t.Fatalf("get = %q %q %v %v", ct, data, ok, err)
	}
	if _, err := os.Stat(filepath.Join(root, "SCH-001", "SCAN-1#original")); err != nil {
		t.Fatalf("file not written: %v", err)
	}
	if _, _, _, err := f.Get(ctx, "SCH-001", "../escape"); err == nil {
		t.Fatal("path traversal was accepted")
	}
	if err := f.DeleteSchool(ctx, "SCH-001"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := f.Get(ctx, "SCH-001", "SCAN-1#original"); ok {
		t.Fatal("DeleteSchool left the file")
	}
}

func TestDBStoreUsesTheTenantStore(t *testing.T) {
	tenants := store.NewMemoryTenants(store.New())
	ctx := context.Background()
	d := NewDB(tenants)
	if err := d.Put(ctx, "SCH-001", "SCAN-DB", "image/png", []byte("db")); err != nil {
		t.Fatal(err)
	}
	ct, data, ok, err := d.Get(ctx, "SCH-001", "SCAN-DB")
	if err != nil || !ok || ct != "image/png" || string(data) != "db" {
		t.Fatalf("get = %q %q %v %v", ct, data, ok, err)
	}
	if _, _, _, err := d.Get(ctx, "SCH-404", "SCAN-DB"); err == nil {
		t.Fatal("unknown school was accepted")
	}
}
