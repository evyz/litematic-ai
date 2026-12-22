// Package files keeps large files, like texture packs, in S3 storage: RustFS in compose, any S3 on a server.
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var ErrNotFound = errors.New("file not found")

// Bucket is one bucket. Keys are paths like packs/<id>/minecraft/stone.png.
type Bucket struct {
	client *minio.Client
	name   string
}

// FromEnv uses S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET, and creates the bucket if it is missing.
func FromEnv(ctx context.Context) (*Bucket, error) {
	endpoint, name := os.Getenv("S3_ENDPOINT"), os.Getenv("S3_BUCKET")
	if endpoint == "" || name == "" {
		return nil, errors.New("S3_ENDPOINT or S3_BUCKET is not set")
	}
	return Open(ctx, endpoint, os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY"), name)
}

func Open(ctx context.Context, endpoint, accessKey, secretKey, name string) (*Bucket, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("S3_ENDPOINT %q is not a URL like http://rustfs:9000", endpoint)
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: u.Scheme == "https",
		// RustFS without RUSTFS_SERVER_DOMAINS only understands bucket names in the path.
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, err
	}
	exists, err := client.BucketExists(ctx, name)
	if err == nil && !exists {
		err = client.MakeBucket(ctx, name, minio.MakeBucketOptions{})
	}
	if err != nil {
		return nil, fmt.Errorf("S3 bucket %s: %w", name, err)
	}
	return &Bucket{client, name}, nil
}

func (b *Bucket) Put(ctx context.Context, key, contentType string, data []byte) error {
	_, err := b.client.PutObject(ctx, b.name, key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType})
	return err
}

// Get returns the file and its size. The caller closes it.
func (b *Bucket) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	object, err := b.client.GetObject(ctx, b.name, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, 0, err
	}
	// GetObject is lazy: Stat makes the request.
	info, err := object.Stat()
	if err != nil {
		object.Close()
		if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	return object, info.Size, nil
}

// DeletePrefix removes every file whose key starts with prefix.
func (b *Bucket) DeletePrefix(ctx context.Context, prefix string) error {
	objects := b.client.ListObjects(ctx, b.name, minio.ListObjectsOptions{Prefix: prefix, Recursive: true})
	var failed error
	for result := range b.client.RemoveObjects(ctx, b.name, objects, minio.RemoveObjectsOptions{}) {
		failed = errors.Join(failed, result.Err)
	}
	return failed
}
