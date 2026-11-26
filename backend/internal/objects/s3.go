package objects

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// s3API is the small slice of S3 the store uses. It is an interface so the
// store's prefix/tenant logic can be tested without a live bucket.
type s3API interface {
	Put(ctx context.Context, bucket, key, contentType string, data []byte) error
	Get(ctx context.Context, bucket, key string) (contentType string, data []byte, ok bool, err error)
	DeletePrefix(ctx context.Context, bucket, prefix string) error
}

// S3 stores images in an S3-compatible bucket. The object key is
// <prefix><school>/<key>, keeping one tenant's scripts separate from another's.
type S3 struct {
	api    s3API
	bucket string
	prefix string
}

func NewS3(api s3API, bucket, prefix string) *S3 {
	if prefix == "" {
		prefix = "solvanta/"
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return &S3{api: api, bucket: bucket, prefix: prefix}
}

// S3FromEnv builds the adapter from OBJECT_STORE_* values, or returns nil when
// the S3 configuration is incomplete.
func S3FromEnv() *S3 {
	raw := strings.TrimSpace(os.Getenv("OBJECT_STORE_URL"))
	bucket := strings.TrimSpace(os.Getenv("OBJECT_STORE_BUCKET"))
	access := strings.TrimSpace(os.Getenv("OBJECT_STORE_ACCESS_KEY"))
	secret := strings.TrimSpace(os.Getenv("OBJECT_STORE_SECRET_KEY"))
	if raw == "" {
		return nil
	}
	if bucket == "" || access == "" || secret == "" {
		log.Printf("object store: OBJECT_STORE_URL is set but OBJECT_STORE_BUCKET/ACCESS_KEY/SECRET_KEY is incomplete; falling back")
		return nil
	}
	endpoint, secure := parseObjectURL(raw)
	if v := strings.TrimSpace(os.Getenv("OBJECT_STORE_SECURE")); v != "" {
		secure = strings.EqualFold(v, "true") || v == "1"
	}
	lookup := minio.BucketLookupPath
	if strings.EqualFold(os.Getenv("OBJECT_STORE_PATH_STYLE"), "false") {
		lookup = minio.BucketLookupDNS
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(access, secret, ""),
		Secure:       secure,
		Region:       strings.TrimSpace(os.Getenv("OBJECT_STORE_REGION")),
		BucketLookup: lookup,
	})
	if err != nil {
		log.Printf("object store: S3 client: %v", err)
		return nil
	}
	return NewS3(&minioAPI{client: client}, bucket, os.Getenv("OBJECT_STORE_PREFIX"))
}

func parseObjectURL(raw string) (endpoint string, secure bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return strings.TrimRight(raw, "/"), false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.TrimRight(raw, "/"), false
	}
	return u.Host, u.Scheme == "https"
}

func (s *S3) objectKey(schoolID, key string) (string, error) {
	if !validSchoolID(schoolID) {
		return "", fmt.Errorf("invalid school id")
	}
	if key == "" || strings.ContainsAny(key, `/\`) || strings.Contains(key, "..") {
		return "", fmt.Errorf("invalid object key")
	}
	return s.prefix + schoolID + "/" + key, nil
}

func (s *S3) Put(ctx context.Context, schoolID, key, contentType string, data []byte) error {
	obj, err := s.objectKey(schoolID, key)
	if err != nil {
		return err
	}
	return s.api.Put(ctx, s.bucket, obj, contentType, data)
}

func (s *S3) Get(ctx context.Context, schoolID, key string) (string, []byte, bool, error) {
	obj, err := s.objectKey(schoolID, key)
	if err != nil {
		return "", nil, false, err
	}
	return s.api.Get(ctx, s.bucket, obj)
}

func (s *S3) DeleteSchool(ctx context.Context, schoolID string) error {
	if !validSchoolID(schoolID) {
		return fmt.Errorf("invalid school id")
	}
	return s.api.DeletePrefix(ctx, s.bucket, s.prefix+schoolID+"/")
}

type minioAPI struct {
	client *minio.Client
}

func (m *minioAPI) Put(ctx context.Context, bucket, key, contentType string, data []byte) error {
	if err := m.ensureBucket(ctx, bucket); err != nil {
		return err
	}
	_, err := m.client.PutObject(ctx, bucket, key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType})
	return err
}

func (m *minioAPI) Get(ctx context.Context, bucket, key string) (string, []byte, bool, error) {
	obj, err := m.client.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		if isNoSuchKey(err) {
			return "", nil, false, nil
		}
		return "", nil, false, err
	}
	defer obj.Close()
	stat, err := obj.Stat()
	if err != nil {
		if isNoSuchKey(err) {
			return "", nil, false, nil
		}
		return "", nil, false, err
	}
	data, err := io.ReadAll(obj)
	if err != nil {
		return "", nil, false, err
	}
	return stat.ContentType, data, true, nil
}

func (m *minioAPI) DeletePrefix(ctx context.Context, bucket, prefix string) error {
	for obj := range m.client.ListObjects(ctx, bucket, minio.ListObjectsOptions{
		Prefix: prefix, Recursive: true,
	}) {
		if obj.Err != nil {
			return obj.Err
		}
		if err := m.client.RemoveObject(ctx, bucket, obj.Key, minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	return nil
}

func (m *minioAPI) ensureBucket(ctx context.Context, bucket string) error {
	ok, err := m.client.BucketExists(ctx, bucket)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	return m.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
}

func isNoSuchKey(err error) bool {
	if err == nil {
		return false
	}
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchKey" || resp.StatusCode == 404
}
