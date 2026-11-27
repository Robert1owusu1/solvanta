package objects

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FS stores images as files under one directory per school. It is the
// single-server object store; an S3-compatible implementation can satisfy the
// same Store interface without touching the handlers.
type FS struct {
	root string
}

func NewFS(root string) *FS {
	return &FS{root: filepath.Clean(root)}
}

// path validates both components so a crafted id cannot escape the root.
func (f *FS) path(schoolID, key string) (string, error) {
	if !validSchoolID(schoolID) {
		return "", fmt.Errorf("invalid school id")
	}
	if key == "" || strings.ContainsAny(key, `/\`) || strings.Contains(key, "..") {
		return "", fmt.Errorf("invalid object key")
	}
	return filepath.Join(f.root, schoolID, key), nil
}

func validSchoolID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func (f *FS) Put(_ context.Context, schoolID, key, contentType string, data []byte) error {
	path, err := f.path(schoolID, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return os.WriteFile(path+".ct", []byte(contentType), 0600)
}

func (f *FS) Get(_ context.Context, schoolID, key string) (string, []byte, bool, error) {
	path, err := f.path(schoolID, key)
	if err != nil {
		return "", nil, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	ct := "application/octet-stream"
	if b, err := os.ReadFile(path + ".ct"); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			ct = v
		}
	}
	return ct, data, true, nil
}

func (f *FS) DeleteSchool(_ context.Context, schoolID string) error {
	if !validSchoolID(schoolID) {
		return fmt.Errorf("invalid school id")
	}
	if err := os.RemoveAll(filepath.Join(f.root, schoolID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
