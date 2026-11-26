package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"trackcore/internal/core/config"
)

// S3 stores blobs in an S3-compatible bucket (AWS S3, MinIO, Ceph RGW...).
// Objects are spooled to a local temporary file first so the size limit
// and SHA-256 are enforced before anything is uploaded, then uploaded with
// a known length (single PUT or multipart, chosen by minio-go).
type S3 struct {
	client *minio.Client
	bucket string
	tmpDir string
}

// S3Options configure the backend.
type S3Options struct {
	Endpoint  string // host[:port], optionally with http:// or https:// prefix
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	UseSSL    bool
	// PathStyle forces path-style bucket addressing (MinIO, tests).
	PathStyle bool
	// TempDir for spooling (default os.TempDir()).
	TempDir   string
	Transport http.RoundTripper
}

// S3OptionsFromConfig maps config.MediaConfig to S3Options.
func S3OptionsFromConfig(c config.MediaConfig) S3Options {
	return S3Options{Endpoint: c.S3Endpoint, Bucket: c.S3Bucket, Region: c.S3Region, AccessKey: c.S3AccessKey.Get(),
		SecretKey: c.S3SecretKey.Get(), UseSSL: c.S3UseSSL}
}

// NewS3 validates options and creates the client (no network I/O).
func NewS3(o S3Options) (*S3, error) {
	ep, secure := o.Endpoint, o.UseSSL
	switch {
	case strings.HasPrefix(ep, "https://"):
		ep, secure = strings.TrimPrefix(ep, "https://"), true
	case strings.HasPrefix(ep, "http://"):
		ep, secure = strings.TrimPrefix(ep, "http://"), false
	}
	ep = strings.TrimSuffix(ep, "/")
	if ep == "" || strings.Contains(ep, "/") {
		return nil, errors.New("media: s3Endpoint must be host[:port]")
	}
	if o.Bucket == "" {
		return nil, errors.New("media: s3Bucket required")
	}
	if o.AccessKey == "" || o.SecretKey == "" {
		return nil, errors.New("media: s3AccessKey and s3SecretKey required")
	}
	opts := &minio.Options{Creds: credentials.NewStaticV4(o.AccessKey, o.SecretKey, ""), Secure: secure,
		Region: o.Region, Transport: o.Transport}
	if o.PathStyle {
		opts.BucketLookup = minio.BucketLookupPath
	}
	c, err := minio.New(ep, opts)
	if err != nil {
		return nil, fmt.Errorf("media: s3 client: %w", err)
	}
	return &S3{client: c, bucket: o.Bucket, tmpDir: o.TempDir}, nil
}

// Name implements Storage.
func (s *S3) Name() string { return "s3" }

// Put implements Storage.
func (s *S3) Put(ctx context.Context, key string, r io.Reader, max int64) (PutResult, error) {
	if !ValidKey(key) {
		return PutResult{}, ErrInvalidKey
	}
	tmp, err := os.CreateTemp(s.tmpDir, "trackcore-media-*")
	if err != nil {
		return PutResult{}, err
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	res, err := hashingLimitedCopy(tmp, ctxReader{ctx, r}, max)
	if err != nil {
		return PutResult{}, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return PutResult{}, err
	}
	_, err = s.client.PutObject(ctx, s.bucket, key, tmp, res.Size, minio.PutObjectOptions{
		ContentType:  "application/octet-stream",
		UserMetadata: map[string]string{"sha256": res.SHA256},
	})
	if err != nil {
		return PutResult{}, mapS3Error(err)
	}
	return res, nil
}

type s3Object struct {
	*minio.Object
	size int64
	mod  time.Time
}

func (o s3Object) Size() int64        { return o.size }
func (o s3Object) ModTime() time.Time { return o.mod }

// Open implements Storage.
func (s *S3) Open(ctx context.Context, key string) (Object, error) {
	if !ValidKey(key) {
		return nil, ErrInvalidKey
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, mapS3Error(err)
	}
	st, err := obj.Stat()
	if err != nil {
		_ = obj.Close()
		return nil, mapS3Error(err)
	}
	return s3Object{Object: obj, size: st.Size, mod: st.LastModified}, nil
}

// Delete implements Storage.
func (s *S3) Delete(ctx context.Context, key string) error {
	if !ValidKey(key) {
		return ErrInvalidKey
	}
	err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
	if err != nil && !errors.Is(mapS3Error(err), ErrNotExist) {
		return mapS3Error(err)
	}
	return nil
}

// mapS3Error converts S3 "not found" responses to ErrNotExist.
func mapS3Error(err error) error {
	if err == nil {
		return nil
	}
	er := minio.ToErrorResponse(err)
	if er.Code == "NoSuchKey" {
		return fmt.Errorf("%w: %s", ErrNotExist, er.Code)
	}
	return err
}
