package filesystem

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

type testSubjectKeyType struct{}

var testSubjectKey = testSubjectKeyType{}

func testGetSubject(ctx context.Context) *string {
	s, ok := ctx.Value(testSubjectKey).(string)
	if !ok {
		return nil
	}
	return &s
}

func testWithSubject(ctx context.Context, subject string) context.Context {
	return context.WithValue(ctx, testSubjectKey, subject)
}

func TestNew(t *testing.T) {
	testLogger, _ := logger.NewForTest()

	t.Run("valid configuration", func(t *testing.T) {
		store, err := New(testLogger, "http://localhost:8000", map[string]string{
			"directory": t.TempDir(),
		}, testGetSubject)
		require.NoError(t, err)
		assert.NotNil(t, store)
		assert.NotEmpty(t, store.secretKey)
	})

	t.Run("with provided secret key", func(t *testing.T) {
		store, err := New(testLogger, "http://localhost:8000", map[string]string{
			"directory":  t.TempDir(),
			"secret_key": "my-secret",
		}, testGetSubject)
		require.NoError(t, err)
		assert.Equal(t, "my-secret", store.secretKey)
	})

	t.Run("missing directory field", func(t *testing.T) {
		_, err := New(testLogger, "http://localhost:8000", map[string]string{}, testGetSubject)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "directory")
	})
}

func TestUploadObject(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()

	t.Run("creates file with nested directories", func(t *testing.T) {
		err := store.UploadObject(ctx, "a/b/c/file.txt", bytes.NewReader([]byte("content")))
		require.NoError(t, err)

		data, err := os.ReadFile(filepath.Join(store.basePath, "a/b/c/file.txt"))
		require.NoError(t, err)
		assert.Equal(t, []byte("content"), data)
	})

	t.Run("overwrites existing file", func(t *testing.T) {
		key := "overwrite.txt"
		require.NoError(t, store.UploadObject(ctx, key, bytes.NewReader([]byte("first"))))
		require.NoError(t, store.UploadObject(ctx, key, bytes.NewReader([]byte("second"))))

		data, err := os.ReadFile(filepath.Join(store.basePath, key))
		require.NoError(t, err)
		assert.Equal(t, []byte("second"), data)
	})

	t.Run("rejects path traversal attempts", func(t *testing.T) {
		err := store.UploadObject(ctx, "../escape.txt", bytes.NewReader([]byte("data")))
		require.Error(t, err)
		assert.Equal(t, te.EInvalid, te.ErrorCode(err))

		_, err = os.Stat(filepath.Join(store.basePath, "escape.txt"))
		assert.True(t, os.IsNotExist(err))
	})

	t.Run("handles read error from body", func(t *testing.T) {
		err := store.UploadObject(ctx, "error.txt", &errorReader{})
		require.Error(t, err)
	})
}

func TestDownloadObject(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()
	content := []byte("test content for download")
	require.NoError(t, store.UploadObject(ctx, "download.txt", bytes.NewReader(content)))

	t.Run("full content", func(t *testing.T) {
		buf := &writeAtBuffer{}
		err := store.DownloadObject(ctx, "download.txt", buf, nil)
		require.NoError(t, err)
		assert.Equal(t, content, buf.data)
	})

	t.Run("range download", func(t *testing.T) {
		buf := &writeAtBuffer{}
		err := store.DownloadObject(ctx, "download.txt", buf, &objectstore.DownloadOptions{
			ContentRange: aws.String("bytes=5-11"),
		})
		require.NoError(t, err)
		assert.Equal(t, []byte("content"), buf.data)
	})

	t.Run("not found", func(t *testing.T) {
		err := store.DownloadObject(ctx, "nonexistent.txt", &writeAtBuffer{}, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("invalid range", func(t *testing.T) {
		err := store.DownloadObject(ctx, "download.txt", &writeAtBuffer{}, &objectstore.DownloadOptions{
			ContentRange: aws.String("invalid"),
		})
		require.Error(t, err)
	})
}

func TestGetObjectStream(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()
	content := []byte("stream content")
	require.NoError(t, store.UploadObject(ctx, "stream.txt", bytes.NewReader(content)))

	t.Run("full content", func(t *testing.T) {
		stream, err := store.GetObjectStream(ctx, "stream.txt", nil)
		require.NoError(t, err)
		defer stream.Body.Close()

		assert.Equal(t, int64(len(content)), stream.ContentLength)

		data, err := io.ReadAll(stream.Body)
		require.NoError(t, err)
		assert.Equal(t, content, data)
	})

	t.Run("range download", func(t *testing.T) {
		stream, err := store.GetObjectStream(ctx, "stream.txt", &objectstore.DownloadOptions{
			ContentRange: aws.String("bytes=0-5"),
		})
		require.NoError(t, err)
		defer stream.Body.Close()

		assert.Equal(t, int64(6), stream.ContentLength)

		data, err := io.ReadAll(stream.Body)
		require.NoError(t, err)
		assert.Equal(t, []byte("stream"), data)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := store.GetObjectStream(ctx, "nonexistent.txt", nil)
		require.Error(t, err)
	})

	t.Run("invalid range closes file", func(t *testing.T) {
		_, err := store.GetObjectStream(ctx, "stream.txt", &objectstore.DownloadOptions{
			ContentRange: aws.String("bad"),
		})
		require.Error(t, err)
	})

	t.Run("range starting at or past the end returns ENotFound", func(t *testing.T) {
		// content is 14 bytes; a range whose start is >= the object size is unsatisfiable and must
		// surface as ENotFound (matching S3), not as a silently empty reader. The log reader's
		// legacy-key fallback depends on this error code.
		for _, r := range []string{"bytes=14-20", "bytes=100-200"} {
			_, err := store.GetObjectStream(ctx, "stream.txt", &objectstore.DownloadOptions{
				ContentRange: aws.String(r),
			})
			require.Error(t, err)
			assert.Equal(t, te.ENotFound, te.ErrorCode(err))
		}
	})

	t.Run("range extending past the end is clamped to the available bytes", func(t *testing.T) {
		stream, err := store.GetObjectStream(ctx, "stream.txt", &objectstore.DownloadOptions{
			ContentRange: aws.String("bytes=7-100"),
		})
		require.NoError(t, err)
		defer stream.Body.Close()

		assert.Equal(t, int64(len(content)-7), stream.ContentLength)
		data, err := io.ReadAll(stream.Body)
		require.NoError(t, err)
		assert.Equal(t, content[7:], data)
	})
}

// TestUploadObjectAtomicOverwrite locks in that an upload reading from the same key it overwrites
// (as compaction does) is not corrupted: the destination is replaced atomically, so the reader that
// streams the old object into the new one sees the original bytes in full rather than a truncated
// file. This is the filesystem-store analogue of S3's atomic PutObject.
func TestUploadObjectAtomicOverwrite(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()

	original := bytes.Repeat([]byte("abcdefghij"), 5000) // 50 KB
	require.NoError(t, store.UploadObject(ctx, "consolidate.txt", bytes.NewReader(original)))

	// Open a streaming reader of the object, then overwrite that same key while streaming from it.
	src, err := store.GetObjectStream(ctx, "consolidate.txt", nil)
	require.NoError(t, err)
	defer src.Body.Close()

	require.NoError(t, store.UploadObject(ctx, "consolidate.txt", src.Body))

	// The overwrite consumed the original content, so the object now holds exactly the original bytes.
	result, err := store.GetObjectStream(ctx, "consolidate.txt", nil)
	require.NoError(t, err)
	defer result.Body.Close()
	data, err := io.ReadAll(result.Body)
	require.NoError(t, err)
	assert.Equal(t, original, data)
}

func TestDoesObjectExist(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, store.UploadObject(ctx, "exists.txt", bytes.NewReader([]byte("data"))))

	t.Run("exists", func(t *testing.T) {
		exists, err := store.DoesObjectExist(ctx, "exists.txt")
		require.NoError(t, err)
		assert.True(t, exists)
	})

	t.Run("does not exist", func(t *testing.T) {
		exists, err := store.DoesObjectExist(ctx, "missing.txt")
		require.NoError(t, err)
		assert.False(t, exists)
	})

	t.Run("rejects path traversal attempts", func(t *testing.T) {
		exists, err := store.DoesObjectExist(ctx, "../etc/passwd")
		require.Error(t, err)
		assert.Equal(t, te.EInvalid, te.ErrorCode(err))
		assert.False(t, exists)
	})
}

func TestGetPresignedURL(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, store.UploadObject(ctx, "presign.txt", bytes.NewReader([]byte("data"))))

	t.Run("generates valid URL", func(t *testing.T) {
		ctxWithSubject := testWithSubject(ctx, "user@example.com")
		presignedURL, err := store.GetPresignedURL(ctxWithSubject, "presign.txt")
		require.NoError(t, err)

		parsed, err := url.Parse(presignedURL)
		require.NoError(t, err)
		assert.Equal(t, "http", parsed.Scheme)
		assert.Equal(t, "localhost:8000", parsed.Host)
		assert.Contains(t, parsed.Path, "/v1/objectstore/presign.txt")

		query := parsed.Query()
		assert.NotEmpty(t, query.Get("X-Amz-Algorithm"))
		assert.NotEmpty(t, query.Get("X-Amz-Credential"))
		assert.NotEmpty(t, query.Get("X-Amz-Date"))
		assert.NotEmpty(t, query.Get("X-Amz-Expires"))
		assert.NotEmpty(t, query.Get("X-Amz-Signature"))
	})

	t.Run("missing subject", func(t *testing.T) {
		_, err := store.GetPresignedURL(ctx, "presign.txt")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no subject")
	})
}

func TestVerifyPresignedURL(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, store.UploadObject(ctx, "verify.txt", bytes.NewReader([]byte("data"))))

	ctxWithSubject := testWithSubject(ctx, "user@example.com")
	validURL, err := store.GetPresignedURL(ctxWithSubject, "verify.txt")
	require.NoError(t, err)

	t.Run("valid URL", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		key, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.NoError(t, err)
		assert.Equal(t, "verify.txt", key)
	})

	t.Run("subject with slashes", func(t *testing.T) {
		ctxWithTRN := testWithSubject(ctx, "trn:job:seed/platform/networking/vpc/job-id")
		trnURL, err := store.GetPresignedURL(ctxWithTRN, "verify.txt")
		require.NoError(t, err)

		parsed, _ := url.Parse(trnURL)
		key, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.NoError(t, err)
		assert.Equal(t, "verify.txt", key)
	})

	t.Run("missing signature parameters", func(t *testing.T) {
		_, err := store.VerifyPresignedURL(ctx, "/v1/objectstore/test.txt")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing required signature")
	})

	t.Run("invalid URL format", func(t *testing.T) {
		_, err := store.VerifyPresignedURL(ctx, "://invalid")
		require.Error(t, err)
	})

	t.Run("invalid date format", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Set("X-Amz-Date", "invalid-date")
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid date")
	})

	t.Run("invalid expires value", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Set("X-Amz-Expires", "not-a-number")
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid expires")
	})

	t.Run("expired URL", func(t *testing.T) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, store.apiURL+pathPrefix+"verify.txt", nil)
		query := req.URL.Query()
		query.Set("X-Amz-Expires", "60")
		req.URL.RawQuery = query.Encode()

		expiredTime := time.Now().Add(-2 * time.Minute)
		signedURI, _, _ := store.signer.PresignHTTP(ctx, aws.Credentials{
			AccessKeyID:     hex.EncodeToString([]byte("user@example.com")),
			SecretAccessKey: store.secretKey,
		}, req, unsignedPayload, awsService, "", expiredTime)

		parsed, _ := url.Parse(signedURI)
		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expired")
	})

	t.Run("tampered signature", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		sig := query.Get("X-Amz-Signature")
		// Flip the last character to ensure it's different from original
		lastChar := sig[len(sig)-1]
		if lastChar == '0' {
			query.Set("X-Amz-Signature", sig[:len(sig)-1]+"1")
		} else {
			query.Set("X-Amz-Signature", sig[:len(sig)-1]+"0")
		}
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "signature mismatch")
	})

	t.Run("tampered expiration", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Set("X-Amz-Expires", "9999")
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
	})

	t.Run("tampered credential", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Set("X-Amz-Credential", "attacker/"+query.Get("X-Amz-Credential"))
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
	})

	t.Run("missing credential", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Del("X-Amz-Credential")
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing credential")
	})

	t.Run("invalid credential format", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		query := parsed.Query()
		query.Set("X-Amz-Credential", "no-slash-here")
		parsed.RawQuery = query.Encode()

		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid credential")
	})

	t.Run("invalid path prefix", func(t *testing.T) {
		parsed, _ := url.Parse(validURL)
		parsed.Path = "/wrong/path/verify.txt"
		_, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid path")
	})

	t.Run("path traversal normalized in URL", func(t *testing.T) {
		// Create file that would be the normalized target
		require.NoError(t, store.UploadObject(ctx, "etc/passwd", bytes.NewReader([]byte("fake"))))

		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, store.apiURL+pathPrefix+"../etc/passwd", nil)
		query := req.URL.Query()
		query.Set("X-Amz-Expires", "60")
		req.URL.RawQuery = query.Encode()

		signedURI, _, _ := store.signer.PresignHTTP(ctx, aws.Credentials{
			AccessKeyID:     "user@example.com",
			SecretAccessKey: store.secretKey,
		}, req, unsignedPayload, awsService, "", time.Now())

		parsed, _ := url.Parse(signedURI)
		// Returns the raw key from URL; the object operations then reject its ".." segment
		key, err := store.VerifyPresignedURL(ctx, parsed.RequestURI())
		require.NoError(t, err)
		assert.Equal(t, "../etc/passwd", key)
	})
}

func TestSymlinkHandling(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()

	t.Run("allows symlink within base", func(t *testing.T) {
		// Create real file
		realDir := filepath.Join(store.basePath, "real")
		require.NoError(t, os.MkdirAll(realDir, 0750))
		require.NoError(t, os.WriteFile(filepath.Join(realDir, "file.txt"), []byte("real content"), 0640))

		// Create symlink within base
		linkPath := filepath.Join(store.basePath, "link")
		require.NoError(t, os.Symlink(realDir, linkPath))

		stream, err := store.GetObjectStream(ctx, "link/file.txt", nil)
		require.NoError(t, err)
		defer stream.Body.Close()

		data, err := io.ReadAll(stream.Body)
		require.NoError(t, err)
		assert.Equal(t, []byte("real content"), data)
	})

	t.Run("rejects symlink escaping base", func(t *testing.T) {
		// Create file outside base
		outsideDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("secret"), 0640))

		// Create symlink pointing outside
		linkPath := filepath.Join(store.basePath, "escape")
		require.NoError(t, os.Symlink(outsideDir, linkPath))

		_, err := store.GetObjectStream(ctx, "escape/secret.txt", nil)
		require.Error(t, err)
	})
}

func TestDeleteObject(t *testing.T) {
	ctx := t.Context()

	newStore := func(t *testing.T) *ObjectStore {
		t.Helper()
		testLogger, _ := logger.NewForTest()
		store, err := New(testLogger, "http://localhost", map[string]string{"directory": t.TempDir()}, nil)
		require.NoError(t, err)
		return store
	}

	t.Run("deletes existing object", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, store.UploadObject(ctx, "a/b/c.txt", bytes.NewReader([]byte("hi"))))
		require.NoError(t, store.deleteObject(ctx, "a/b/c.txt"))
		_, err := os.Stat(filepath.Join(store.basePath, "a/b/c.txt"))
		require.True(t, os.IsNotExist(err))
	})

	t.Run("pruning: removes empty parent directories", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, store.UploadObject(ctx, "a/b/c.txt", bytes.NewReader([]byte("hi"))))
		require.NoError(t, store.deleteObject(ctx, "a/b/c.txt"))
		_, err := os.Stat(filepath.Join(store.basePath, "a"))
		require.True(t, os.IsNotExist(err), "empty parent dir should be pruned")
	})

	t.Run("pruning: stops at non-empty directory", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, store.UploadObject(ctx, "a/b/c.txt", bytes.NewReader([]byte("hi"))))
		require.NoError(t, store.UploadObject(ctx, "a/other.txt", bytes.NewReader([]byte("hi"))))
		require.NoError(t, store.deleteObject(ctx, "a/b/c.txt"))
		_, err := os.Stat(filepath.Join(store.basePath, "a"))
		require.NoError(t, err, "non-empty parent dir should be kept")
	})

	t.Run("returns nil for non-existent key", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, store.deleteObject(ctx, "does/not/exist.txt"))
	})

	t.Run("returns error for empty key", func(t *testing.T) {
		store := newStore(t)
		err := store.deleteObject(ctx, "")
		require.Error(t, err)
		assert.Equal(t, te.EInvalid, te.ErrorCode(err))
	})
}

func TestSanitizeKeyRejectsDotDotSegments(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": t.TempDir()}, testGetSubject)
	require.NoError(t, err)
	ctx := testWithSubject(t.Context(), "user@example.com")

	// Each key would stay under basePath once cleaned, but climbs out of the folder it was built in.
	invalidKeys := []string{
		"..",
		"../escape.txt",
		"a/../b",
		"modules/m1/v1/metadata/../../../m2/v2/metadata/root",
		"a/b/..",
	}

	for _, key := range invalidKeys {
		t.Run(key, func(t *testing.T) {
			assertInvalid := func(err error) {
				t.Helper()
				require.Error(t, err)
				assert.Equal(t, te.EInvalid, te.ErrorCode(err))
			}

			assertInvalid(store.UploadObject(ctx, key, bytes.NewReader([]byte("data"))))
			assertInvalid(store.DownloadObject(ctx, key, &writeAtBuffer{}, nil))
			_, err := store.GetObjectStream(ctx, key, nil)
			assertInvalid(err)
			_, err = store.DoesObjectExist(ctx, key)
			assertInvalid(err)
			_, err = store.GetPresignedURL(ctx, key)
			assertInvalid(err)
			assertInvalid(store.DeleteObjects(ctx, []string{key}))
		})
	}

	t.Run("allows dots that are not a whole segment", func(t *testing.T) {
		for _, key := range []string{"a/..b/c", "a/b../c", "a/v1.0.0/file", ".hidden"} {
			_, err := store.sanitizeKey(key)
			assert.NoError(t, err, key)
		}
	})
}

type writeAtBuffer struct {
	data []byte
}

func (w *writeAtBuffer) WriteAt(p []byte, off int64) (int, error) {
	end := int(off) + len(p)
	if end > len(w.data) {
		newData := make([]byte, end)
		copy(newData, w.data)
		w.data = newData
	}
	copy(w.data[off:], p)
	return len(p), nil
}

type errorReader struct{}

func (e *errorReader) Read(_ []byte) (int, error) {
	return 0, errors.New("read error")
}

func TestUploadObjectIfAbsent(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	dir := t.TempDir()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": dir}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()

	require.NoError(t, store.UploadObject(ctx, "audit/tile/0/000", strings.NewReader("first"), objectstore.WithIfAbsent()))

	// A second create-if-absent upload is refused and leaves the object unchanged.
	err = store.UploadObject(ctx, "audit/tile/0/000", strings.NewReader("second"), objectstore.WithIfAbsent())
	assert.ErrorIs(t, err, objectstore.ErrObjectExists)

	data, err := os.ReadFile(filepath.Join(dir, "audit/tile/0/000"))
	require.NoError(t, err)
	assert.Equal(t, "first", string(data))

	// No temp files are left behind by either upload.
	entries, err := os.ReadDir(filepath.Join(dir, "audit/tile/0"))
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	// A plain upload still overwrites.
	require.NoError(t, store.UploadObject(ctx, "audit/tile/0/000", strings.NewReader("third")))
	data, err = os.ReadFile(filepath.Join(dir, "audit/tile/0/000"))
	require.NoError(t, err)
	assert.Equal(t, "third", string(data))
}

func TestUploadObjectIfAbsentConcurrent(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	dir := t.TempDir()
	store, err := New(testLogger, "http://localhost:8000", map[string]string{"directory": dir}, testGetSubject)
	require.NoError(t, err)
	ctx := t.Context()

	const uploaders = 16
	results := make([]error, uploaders)
	var wg sync.WaitGroup
	for i := range uploaders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = store.UploadObject(ctx, "audit/key", strings.NewReader(fmt.Sprintf("writer-%d", i)), objectstore.WithIfAbsent())
		}()
	}
	wg.Wait()

	winner := -1
	for i, err := range results {
		if err == nil {
			assert.Equal(t, -1, winner, "more than one upload succeeded")
			winner = i
			continue
		}
		assert.ErrorIs(t, err, objectstore.ErrObjectExists)
	}
	require.NotEqual(t, -1, winner, "no upload succeeded")

	data, err := os.ReadFile(filepath.Join(dir, "audit/key"))
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("writer-%d", winner), string(data))
}
