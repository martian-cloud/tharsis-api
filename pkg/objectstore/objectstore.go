// Package objectstore package
package objectstore

//go:generate go tool mockery --name ObjectStore --inpackage --case underscore

import (
	"context"
	"errors"
	"io"
)

// ErrObjectExists is returned by UploadObject with WithIfAbsent when an object already exists at the key.
var ErrObjectExists = errors.New("object already exists")

// UploadOptions are the options an UploadObject call was given, built from its UploadOption values.
type UploadOptions struct {
	// IfAbsent writes the object only if its key doesn't exist yet; see WithIfAbsent.
	IfAbsent bool
}

// UploadOption sets an option on an UploadObject call.
type UploadOption func(*UploadOptions)

// WithIfAbsent makes the upload create-if-absent: the object is written only if its key doesn't exist, and
// otherwise UploadObject returns ErrObjectExists and leaves the existing object unchanged. The check and the
// write are one atomic operation, so of several concurrent uploads to one key exactly one succeeds.
func WithIfAbsent() UploadOption {
	return func(o *UploadOptions) {
		o.IfAbsent = true
	}
}

// BuildUploadOptions applies opts to a zero UploadOptions. Plugins call it at the start of UploadObject.
func BuildUploadOptions(opts ...UploadOption) UploadOptions {
	var options UploadOptions
	for _, opt := range opts {
		opt(&options)
	}
	return options
}

// DownloadOptions provides options for downloading an object from the object store
type DownloadOptions struct {
	ContentRange *string
}

// GetObjectStreamOutput is the result of GetObjectStream.
type GetObjectStreamOutput struct {
	Body          io.ReadCloser
	ContentLength int64
}

// ObjectStore interface
type ObjectStore interface {
	UploadObject(ctx context.Context, key string, body io.Reader, opts ...UploadOption) error
	DownloadObject(ctx context.Context, key string, w io.WriterAt, option *DownloadOptions) error
	GetObjectStream(ctx context.Context, key string, options *DownloadOptions) (*GetObjectStreamOutput, error)
	GetPresignedURL(ctx context.Context, key string) (string, error)
	DoesObjectExist(ctx context.Context, key string) (bool, error)
	VerifyPresignedURL(ctx context.Context, urlStr string) (string, error)
	DeleteObjects(ctx context.Context, keys []string) error
}
