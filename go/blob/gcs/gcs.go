// Package gcs registers the Google Cloud Storage driver for the gcp provider of package blob.
package gcs

import (
	"context"
	"errors"
	"io"

	"cloud.google.com/go/storage"
	"github.com/elaous/cloudgear/go/blob"
	"google.golang.org/api/iterator"
)

func init() { blob.Register("gcp", newDriver) }

type driver struct {
	client *storage.Client
	bucket string
}

func newDriver(ctx context.Context, bucket string, _ blob.DriverOptions) (blob.Driver, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	return &driver{client: client, bucket: bucket}, nil
}

func (d *driver) Client() any { return d.client }

func (d *driver) Close() error { return d.client.Close() }

func (d *driver) object(key string) *storage.ObjectHandle {
	return d.client.Bucket(d.bucket).Object(key)
}

func (d *driver) Get(ctx context.Context, key string) ([]byte, bool, error) {
	reader, err := d.object(key).NewReader(ctx)
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	return data, err == nil, err
}

func (d *driver) Put(ctx context.Context, key string, data []byte, contentType string) error {
	writer := d.object(key).NewWriter(ctx)
	writer.ChunkSize = 0
	if contentType != "" {
		writer.ContentType = contentType
	}
	if _, err := writer.Write(data); err != nil {
		_ = writer.Close()
		return err
	}
	return writer.Close()
}

func (d *driver) Delete(ctx context.Context, key string) error {
	if err := d.object(key).Delete(ctx); err != nil && !errors.Is(err, storage.ErrObjectNotExist) {
		return err
	}
	return nil
}

func (d *driver) List(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	it := d.client.Bucket(d.bucket).Objects(ctx, &storage.Query{Prefix: prefix})
	for {
		attrs, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return keys, nil
		}
		if err != nil {
			return nil, err
		}
		keys = append(keys, attrs.Name)
	}
}

func (d *driver) Exists(ctx context.Context, key string) (bool, error) {
	if _, err := d.object(key).Attrs(ctx); err != nil {
		if errors.Is(err, storage.ErrObjectNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
