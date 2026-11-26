package objects

import (
	"context"

	"solvanta/backend/internal/store"
)

// tenanter is the slice of store.Tenants the DB adapter needs.
type tenanter interface {
	For(schoolID string) (store.Store, error)
}

// DB is the backwards-compatible store: images remain in the existing
// scan_images table. It is the default when OBJECT_STORE_DIR is unset.
type DB struct {
	tenants tenanter
}

func NewDB(tenants tenanter) *DB { return &DB{tenants: tenants} }

func (d *DB) Put(_ context.Context, schoolID, key, contentType string, data []byte) error {
	st, err := d.tenants.For(schoolID)
	if err != nil {
		return err
	}
	return st.SaveScanImage(key, contentType, data)
}

func (d *DB) Get(_ context.Context, schoolID, key string) (string, []byte, bool, error) {
	st, err := d.tenants.For(schoolID)
	if err != nil {
		return "", nil, false, err
	}
	ct, data, ok := st.ScanImage(key)
	return ct, data, ok, nil
}

func (d *DB) DeleteSchool(_ context.Context, _ string) error {
	// Deleting the school's store drops the schema/table that holds the
	// images. Nothing extra to do here.
	return nil
}
