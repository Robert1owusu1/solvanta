// Package objects is the storage seam for examination images.
//
// Production can point OBJECT_STORE_DIR at a directory (or, later, an S3
// adapter can satisfy the same interface) so the PostgreSQL database holds
// records and references rather than megabytes of student scripts. The DB
// implementation keeps the original table for development and for existing
// deployments that have not configured a directory yet.
package objects

import (
	"context"
	"os"
)

// Store stores one immutable image under a school-scoped key.
type Store interface {
	// Put writes data under (schoolID, key). Replacing an existing key is
	// allowed; the caller deliberately re-uploads the same page only when it
	// means to.
	Put(ctx context.Context, schoolID, key, contentType string, data []byte) error
	// Get returns the image and its content type. ok is false when the key
	// does not exist.
	Get(ctx context.Context, schoolID, key string) (contentType string, data []byte, ok bool, err error)
	// DeleteSchool removes every object for a tenant. Used by school deletion.
	DeleteSchool(ctx context.Context, schoolID string) error
}

// FromEnv chooses the object store: OBJECT_STORE_DIR uses the filesystem;
// otherwise the database-backed fallback is used.
func FromEnv(tenants tenanter) Store {
	if s := S3FromEnv(); s != nil {
		return s
	}
	if dir := os.Getenv("OBJECT_STORE_DIR"); dir != "" {
		return NewFS(dir)
	}
	return NewDB(tenants)
}
