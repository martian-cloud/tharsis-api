// Package filesystem package
package filesystem

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

// SubjectFunc extracts the authenticated subject from a context.
// Callers provide this at construction time (e.g. auth.GetSubject).
type SubjectFunc func(ctx context.Context) *string

const (
	// presignURLExpiration is the duration for which presigned URLs are valid
	presignURLExpiration = 1 * time.Minute
	// AWS constants for SigV4
	awsService         = "s3"
	unsignedPayload    = "UNSIGNED-PAYLOAD"
	amzDateFormat      = "20060102T150405Z"
	pathPrefix         = "/v1/objectstore/"
	amzDateParam       = "X-Amz-Date"
	amzExpiresParam    = "X-Amz-Expires"
	amzSignatureParam  = "X-Amz-Signature"
	amzCredentialParam = "X-Amz-Credential"
)

// sectionReadCloser wraps a SectionReader with a closer
type sectionReadCloser struct {
	*io.SectionReader
	closer io.Closer
}

func (s *sectionReadCloser) Close() error { return s.closer.Close() }

// ObjectStore implementation for local filesystem
type ObjectStore struct {
	logger      logger.Logger
	subjectFunc SubjectFunc
	basePath    string
	apiURL      string
	signer      *v4.Signer
	secretKey   string
}

// New returns a filesystem implementation of the ObjectStore interface
func New(logger logger.Logger, apiURL string, pluginData map[string]string, subjectFunc SubjectFunc) (*ObjectStore, error) {
	basePath, ok := pluginData["directory"]
	if !ok {
		return nil, errors.New("filesystem object store plugin is missing the 'directory' field")
	}

	// Auto-generate secret key if not provided
	secretKey := pluginData["secret_key"]
	if secretKey == "" {
		generated, err := generateSecretKey()
		if err != nil {
			return nil, fmt.Errorf("failed to generate secret key: %w", err)
		}
		secretKey = generated
	}

	return &ObjectStore{
		logger:      logger,
		subjectFunc: subjectFunc,
		basePath:    basePath,
		apiURL:      apiURL,
		signer:      v4.NewSigner(),
		secretKey:   secretKey,
	}, nil
}

// UploadObject uploads an object to the filesystem.
//
// The write is atomic: the body is streamed to a temporary file in the same directory and then
// renamed over the destination. This matches S3's PutObject semantics (a reader of the key sees
// either the old object or the new one in full, never a partially written file) and, critically,
// never truncates the destination in place. Compaction reads a stream's chunks and rewrites them
// into the same consolidated key; an in-place O_TRUNC there would zero the object before the
// streaming reader finished consuming it, corrupting the log.
func (f *ObjectStore) UploadObject(ctx context.Context, key string, body io.Reader, opts ...objectstore.UploadOption) error {
	options := objectstore.BuildUploadOptions(opts...)

	fullPath, err := f.sanitizeKey(key)
	if err != nil {
		return err
	}

	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0750); err != nil {
		f.logger.WithContextFields(ctx).Errorf("failed to create directory for key %s: %v", key, err)
		return err
	}

	// Create the temp file in the same directory so the rename stays on one filesystem (and is
	// therefore atomic). It is removed on any failure path; on success the rename consumes it.
	tmp, err := os.CreateTemp(dir, ".upload-*.tmp")
	if err != nil {
		f.logger.WithContextFields(ctx).Errorf("failed to create temp file for key %s: %v", key, err)
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			if rmErr := os.Remove(tmpName); rmErr != nil && !os.IsNotExist(rmErr) {
				f.logger.WithContextFields(ctx).Errorf("failed to remove temp file %s: %v", tmpName, rmErr)
			}
		}
	}()

	if _, err := io.Copy(tmp, body); err != nil {
		_ = tmp.Close()
		f.logger.WithContextFields(ctx).Errorf("failed to write file for key %s: %v", key, err)
		return err
	}

	if err := tmp.Close(); err != nil {
		f.logger.WithContextFields(ctx).Errorf("failed to close temp file for key %s: %v", key, err)
		return err
	}

	// CreateTemp makes the file 0600; match the permissions the in-place writer used.
	if err := os.Chmod(tmpName, 0640); err != nil {
		f.logger.WithContextFields(ctx).Errorf("failed to chmod temp file for key %s: %v", key, err)
		return err
	}

	if options.IfAbsent {
		// A hard link fails if the target exists, so the check and the write are one atomic step and of several
		// concurrent uploads exactly one wins. The temp file is removed by the deferred cleanup either way; the
		// link keeps the data.
		if err := os.Link(tmpName, fullPath); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return objectstore.ErrObjectExists
			}
			f.logger.WithContextFields(ctx).Errorf("failed to commit file for key %s: %v", key, err)
			return err
		}
		return nil
	}

	if err := os.Rename(tmpName, fullPath); err != nil {
		f.logger.WithContextFields(ctx).Errorf("failed to commit file for key %s: %v", key, err)
		return err
	}
	committed = true

	return nil
}

// DownloadObject downloads an object from the filesystem
func (f *ObjectStore) DownloadObject(ctx context.Context, key string, w io.WriterAt, options *objectstore.DownloadOptions) error {
	fullPath, err := f.sanitizeKey(key)
	if err != nil {
		return err
	}

	file, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return te.New("key %s not found", key, te.WithErrorCode(te.ENotFound))
		}
		f.logger.WithContextFields(ctx).Errorf("failed to open file for key %s: %v", key, err)
		return err
	}
	defer file.Close()

	var reader io.Reader = file

	if options != nil && options.ContentRange != nil {
		offset, length, err := parseRange(*options.ContentRange)
		if err != nil {
			return te.New("invalid range %s for key %s", *options.ContentRange, key, te.WithErrorCode(te.EInvalid))
		}
		reader = io.NewSectionReader(file, offset, length)
	}

	buf := make([]byte, 32*1024)
	var offset int64
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			if _, writeErr := w.WriteAt(buf[:n], offset); writeErr != nil {
				return writeErr
			}
			offset += int64(n)
		}

		if readErr == io.EOF {
			break
		}

		if readErr != nil {
			return readErr
		}
	}

	return nil
}

// GetObjectStream returns an object stream for the object at the specified key
func (f *ObjectStore) GetObjectStream(ctx context.Context, key string, options *objectstore.DownloadOptions) (*objectstore.GetObjectStreamOutput, error) {
	fullPath, err := f.sanitizeKey(key)
	if err != nil {
		return nil, err
	}

	file, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, te.New("key %s not found", key, te.WithErrorCode(te.ENotFound))
		}
		f.logger.WithContextFields(ctx).Errorf("failed to open file for key %s: %v", key, err)
		return nil, err
	}

	if options != nil && options.ContentRange != nil {
		offset, length, err := parseRange(*options.ContentRange)
		if err != nil {
			file.Close()
			return nil, te.New("invalid range %s for key %s", *options.ContentRange, key, te.WithErrorCode(te.EInvalid))
		}

		info, err := file.Stat()
		if err != nil {
			file.Close()
			f.logger.WithContextFields(ctx).Errorf("failed to stat file for key %s: %v", key, err)
			return nil, err
		}

		// A range whose start is at or past the end of the object is unsatisfiable. S3 returns
		// InvalidRange (mapped to ENotFound) for this; match that here so callers that rely on
		// ENotFound to fall back (e.g. the log reader's legacy-key fallback) behave identically on
		// the filesystem store rather than receiving a silently empty reader.
		if offset >= info.Size() {
			file.Close()
			return nil, te.New("range start %d is at or past the end of object %s (size %d)", offset, key, info.Size(), te.WithErrorCode(te.ENotFound))
		}

		// Clamp the length to the bytes actually available so ContentLength is accurate when the
		// requested range runs past the end (SectionReader already stops at EOF).
		if offset+length > info.Size() {
			length = info.Size() - offset
		}

		return &objectstore.GetObjectStreamOutput{
			Body:          &sectionReadCloser{io.NewSectionReader(file, offset, length), file},
			ContentLength: length,
		}, nil
	}

	info, err := file.Stat()
	if err != nil {
		file.Close()
		f.logger.WithContextFields(ctx).Errorf("failed to stat file for key %s: %v", key, err)
		return nil, err
	}

	return &objectstore.GetObjectStreamOutput{
		Body:          file,
		ContentLength: info.Size(),
	}, nil
}

// DoesObjectExist returns a boolean indicating an object's existence
func (f *ObjectStore) DoesObjectExist(_ context.Context, key string) (bool, error) {
	fullPath, err := f.sanitizeKey(key)
	if err != nil {
		return false, err
	}

	_, err = os.Stat(fullPath)
	if err == nil {
		return true, nil
	}

	if os.IsNotExist(err) {
		return false, nil
	}

	return false, err
}

// GetPresignedURL generates a presigned URL using AWS Signature V4
func (f *ObjectStore) GetPresignedURL(ctx context.Context, key string) (string, error) {
	if _, err := f.sanitizeKey(key); err != nil {
		return "", err
	}

	subject := f.subjectFunc(ctx)
	if subject == nil {
		return "", te.New("no subject found in context", te.WithErrorCode(te.EUnauthorized))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.apiURL, nil)
	if err != nil {
		return "", te.Wrap(err, "failed to create request", te.WithErrorCode(te.EInternal))
	}
	// Set the key as the decoded path rather than parsing it as part of a URL string, where a "?", "#" or "%"
	// in the key would end the path or be read as an escape, so the URL would be signed for a different key.
	req.URL.Path += pathPrefix + key

	// Set expiration in query params before signing
	query := req.URL.Query()
	query.Set(amzExpiresParam, fmt.Sprintf("%d", int64(presignURLExpiration.Seconds())))
	req.URL.RawQuery = query.Encode()

	signedURI, _, err := f.signer.PresignHTTP(ctx, aws.Credentials{
		AccessKeyID:     hex.EncodeToString([]byte(*subject)),
		SecretAccessKey: f.secretKey,
	}, req, unsignedPayload, awsService, "", time.Now())
	if err != nil {
		return "", te.Wrap(err, "failed to sign request", te.WithErrorCode(te.EInternal))
	}

	return signedURI, nil
}

// VerifyPresignedURL verifies an AWS SigV4 presigned URL
func (f *ObjectStore) VerifyPresignedURL(ctx context.Context, urlStr string) (string, error) {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return "", te.New("invalid URL format", te.WithErrorCode(te.EInvalid))
	}

	query := parsedURL.Query()
	amzDate := query.Get(amzDateParam)
	expires := query.Get(amzExpiresParam)
	providedSignature := query.Get(amzSignatureParam)

	if amzDate == "" || expires == "" || providedSignature == "" {
		return "", te.New("missing required signature parameters", te.WithErrorCode(te.EInvalid))
	}

	requestTime, err := time.Parse(amzDateFormat, amzDate)
	if err != nil {
		return "", te.New("invalid date format", te.WithErrorCode(te.EInvalid))
	}

	// Parse expiration
	var expiresSeconds int64
	if _, err := fmt.Sscanf(expires, "%d", &expiresSeconds); err != nil {
		return "", te.New("invalid expires value", te.WithErrorCode(te.EInvalid))
	}

	// Check if expired
	if time.Now().UTC().After(requestTime.Add(time.Duration(expiresSeconds) * time.Second)) {
		return "", te.New("presigned URL has expired", te.WithErrorCode(te.EForbidden))
	}

	// Extract credential and get access key (subject)
	credential := query.Get(amzCredentialParam)
	if credential == "" {
		return "", te.New("missing credential", te.WithErrorCode(te.EInvalid))
	}

	accessKey, _, found := strings.Cut(credential, "/")
	if !found {
		return "", te.New("invalid credential format", te.WithErrorCode(te.EInvalid))
	}

	// Extract key from path
	key, found := strings.CutPrefix(parsedURL.Path, pathPrefix)
	if !found {
		return "", te.New("invalid path", te.WithErrorCode(te.EInvalid))
	}

	// Parse API URL to get scheme and host
	apiURL, err := url.Parse(f.apiURL)
	if err != nil {
		return "", te.New("invalid API URL configuration", te.WithErrorCode(te.EInternal))
	}

	// Build the original request URL using API URL's scheme/host and incoming path. The decoded path is set
	// directly: re-parsing it as a URL string would read a decoded "?" or "#" as the end of the path, so the
	// signature would cover only part of the key that is served, and a decoded "%" as a bad escape.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL.Scheme+"://"+apiURL.Host, nil)
	if err != nil {
		return "", te.Wrap(err, "failed to create request", te.WithErrorCode(te.EInternal))
	}
	req.URL.Path = parsedURL.Path

	// Include query params that were part of the original signature
	reqQuery := req.URL.Query()
	reqQuery.Set(amzExpiresParam, expires)
	req.URL.RawQuery = reqQuery.Encode()

	// Sign the request with the same timestamp
	signedURI, _, err := f.signer.PresignHTTP(ctx, aws.Credentials{
		AccessKeyID:     accessKey,
		SecretAccessKey: f.secretKey,
	}, req, unsignedPayload, awsService, "", requestTime)
	if err != nil {
		return "", te.Wrap(err, "failed to verify signature", te.WithErrorCode(te.EForbidden))
	}

	// Parse signed URI and extract signature
	signedURL, err := url.Parse(signedURI)
	if err != nil {
		return "", te.Wrap(err, "failed to parse signed URL", te.WithErrorCode(te.EInternal))
	}

	expectedSignature := signedURL.Query().Get(amzSignatureParam)

	// Compare signatures using constant-time comparison
	if subtle.ConstantTimeCompare([]byte(expectedSignature), []byte(providedSignature)) != 1 {
		return "", te.New("signature mismatch", te.WithErrorCode(te.EForbidden))
	}

	return key, nil
}

// DeleteObjects removes each key in turn. Missing keys are not errors.
func (f *ObjectStore) DeleteObjects(ctx context.Context, keys []string) error {
	// The local filesystem has no batch delete, so remove each key individually.
	for _, key := range keys {
		if err := f.deleteObject(ctx, key); err != nil {
			return err
		}
	}

	return nil
}

// deleteObject deletes a single object from the filesystem. Returns nil if the object does not exist.
// After removing the file, empty parent directories up to basePath are pruned.
func (f *ObjectStore) deleteObject(_ context.Context, key string) error {
	fullPath, err := f.sanitizeKey(key)
	if err != nil {
		return err
	}

	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return err
	}

	// Prune empty parent directories up to basePath. os.Remove fails on a
	// non-empty directory (ENOTEMPTY), so the loop stops naturally.
	for dir := filepath.Dir(fullPath); dir != f.basePath && strings.HasPrefix(dir, f.basePath); dir = filepath.Dir(dir) {
		if err := os.Remove(dir); err != nil {
			break
		}
	}

	return nil
}

// sanitizeKey validates and sanitizes the key to prevent path traversal
func (f *ObjectStore) sanitizeKey(key string) (string, error) {
	if key == "" {
		return "", te.New("object key cannot be empty", te.WithErrorCode(te.EInvalid))
	}

	// Reject ".." segments outright rather than letting filepath.Clean resolve them: cleaning keeps
	// the path under basePath, but would still let a key climb out of the folder its caller built it
	// in (e.g. one module's metadata reading another's). S3 treats ".." as literal key bytes.
	if slices.Contains(strings.Split(filepath.ToSlash(key), "/"), "..") {
		return "", te.New("object key cannot contain a '..' segment", te.WithErrorCode(te.EInvalid))
	}

	fullPath := filepath.Join(f.basePath, filepath.Clean("/"+key))

	// Validate symlinks resolve within base (only if path exists)
	safe, err := isSafePath(f.basePath, fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Path doesn't exist, skip symlink validation
			return fullPath, nil
		}
		return "", err
	}

	if !safe {
		return "", te.New("invalid key", te.WithErrorCode(te.EInvalid))
	}

	return fullPath, nil
}

// isSafePath checks if userPath resolves to a location within base directory
func isSafePath(base, userPath string) (bool, error) {
	evaluatedUserPath, err := filepath.EvalSymlinks(userPath)
	if err != nil {
		return false, err
	}

	absUserPath, err := filepath.Abs(evaluatedUserPath)
	if err != nil {
		return false, err
	}

	evaluatedBasePath, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false, err
	}

	absBasePath, err := filepath.Abs(evaluatedBasePath)
	if err != nil {
		return false, err
	}

	// Check prefix (after cleaning)
	rel, err := filepath.Rel(absBasePath, absUserPath)
	if err != nil {
		return false, err
	}

	return !strings.HasPrefix(rel, ".."), nil
}

// generateSecretKey generates a random secret key
func generateSecretKey() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// parseRange parses a Content-Range header value
func parseRange(rangeStr string) (offset, length int64, err error) {
	after, found := strings.CutPrefix(rangeStr, "bytes=")
	if !found {
		return 0, 0, errors.New("invalid range format")
	}

	startStr, endStr, found := strings.Cut(after, "-")
	if !found {
		return 0, 0, errors.New("invalid range format")
	}

	var start, end int64
	if _, err := fmt.Sscanf(startStr, "%d", &start); err != nil {
		return 0, 0, errors.New("invalid range format")
	}

	if _, err := fmt.Sscanf(endStr, "%d", &end); err != nil {
		return 0, 0, errors.New("invalid range format")
	}

	return start, end - start + 1, nil
}
