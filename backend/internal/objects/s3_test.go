package objects

import (
	"context"
	"strings"
	"testing"
)

type fakeS3 struct {
	objects map[string][]byte
	types   map[string]string
}

func newFakeS3() *fakeS3 {
	return &fakeS3{objects: map[string][]byte{}, types: map[string]string{}}
}

func (f *fakeS3) Put(_ context.Context, _ string, key, ct string, data []byte) error {
	f.objects[key] = append([]byte(nil), data...)
	f.types[key] = ct
	return nil
}

func (f *fakeS3) Get(_ context.Context, _ string, key string) (string, []byte, bool, error) {
	data, ok := f.objects[key]
	if !ok {
		return "", nil, false, nil
	}
	return f.types[key], append([]byte(nil), data...), true, nil
}

func (f *fakeS3) DeletePrefix(_ context.Context, _ string, prefix string) error {
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			delete(f.objects, k)
			delete(f.types, k)
		}
	}
	return nil
}

func TestS3StoreUsesTenantPrefixAndDeletesOnlyThatSchool(t *testing.T) {
	f := newFakeS3()
	s := NewS3(f, "bucket", "schools/")
	ctx := context.Background()
	if err := s.Put(ctx, "SCH-001", "SCAN-1#original", "image/jpeg", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "SCH-002", "SCAN-1", "image/png", []byte("b")); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.objects["schools/SCH-001/SCAN-1#original"]; !ok {
		t.Fatalf("object key = %v", f.objects)
	}
	if ct, data, ok, err := s.Get(ctx, "SCH-001", "SCAN-1#original"); err != nil || !ok || ct != "image/jpeg" || string(data) != "a" {
		t.Fatalf("get = %q %q %v %v", ct, data, ok, err)
	}
	if err := s.DeleteSchool(ctx, "SCH-001"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := s.Get(ctx, "SCH-001", "SCAN-1#original"); ok {
		t.Fatal("deleted school object still present")
	}
	if _, _, ok, _ := s.Get(ctx, "SCH-002", "SCAN-1"); !ok {
		t.Fatal("another school's object was deleted")
	}
	if _, _, _, err := s.Get(ctx, "SCH-001", "../escape"); err == nil {
		t.Fatal("path traversal accepted")
	}
}
