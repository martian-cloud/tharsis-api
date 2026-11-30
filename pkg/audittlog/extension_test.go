package audittlog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/filesystem"
)

func testExtension(from int64, count int) *Extension {
	hashes := make([][]byte, count)
	for i := range hashes {
		h := sha256.Sum256(fmt.Appendf(nil, "event %d", from+int64(i)))
		hashes[i] = h[:]
	}
	return &Extension{Origin: Origin(testLogID), From: from, Timestamp: time.UnixMilli(1793577600123).UTC(), EventHashes: hashes}
}

func TestExtensionRoundTrip(t *testing.T) {
	extension := testExtension(300, 3)
	assert.Equal(t, int64(303), extension.To())

	data, err := extension.Marshal()
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data),
		"tharsis-audit/extension/v1\n"+Origin(testLogID)+"\n300\n303\ntimestamp 1793577600123\n\n"))
	assert.Len(t, data, strings.Index(string(data), "\n\n")+2+3*32)

	parsed, err := parseExtension(data)
	require.NoError(t, err)
	assert.Equal(t, extension, parsed)
}

func TestExtensionMarshalRejectsInvalid(t *testing.T) {
	for name, extension := range map[string]*Extension{
		"no event hashes": {Origin: Origin(testLogID), From: 3},
		"negative from":   {Origin: Origin(testLogID), From: -1, EventHashes: testExtension(0, 1).EventHashes},
		"bad origin":      {Origin: "bad origin", EventHashes: testExtension(0, 1).EventHashes},
		"short hash":      {Origin: Origin(testLogID), EventHashes: [][]byte{{1, 2, 3}}},
		"bad timestamp":   {Origin: Origin(testLogID), EventHashes: testExtension(0, 1).EventHashes, Timestamp: time.UnixMilli(-1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := extension.Marshal()
			assert.Error(t, err)
		})
	}
}

func TestParseExtensionRejectsMalformed(t *testing.T) {
	valid, err := testExtension(10, 2).Marshal()
	require.NoError(t, err)
	header, hashes, _ := bytes.Cut(valid, []byte("\n\n"))
	withHeader := func(h string) []byte { return append([]byte(h+"\n\n"), hashes...) }

	tests := map[string][]byte{
		"wrong format":         bytes.Replace(valid, []byte("extension/v1"), []byte("extension/v2"), 1),
		"truncated header":     header,
		"invalid origin":       bytes.Replace(valid, []byte(Origin(testLogID)), []byte("bad origin"), 1),
		"from leading zero":    withHeader(strings.Replace(string(header), "\n10\n", "\n010\n", 1)),
		"to not above from":    withHeader(strings.Replace(string(header), "\n12\n", "\n10\n", 1)),
		"timestamp no prefix":  withHeader(strings.Replace(string(header), "timestamp ", "", 1)),
		"one hash short":       valid[:len(valid)-32],
		"one byte extra":       append(bytes.Clone(valid), 0),
		"no blank line":        append([]byte(string(header)+"\nx\n"), hashes...),
		"timestamp not number": withHeader(strings.Replace(string(header), "timestamp 1793577600123", "timestamp soon", 1)),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseExtension(data)
			assert.ErrorIs(t, err, ErrMalformedExtension)
		})
	}
}

func TestReadAndFollowExtensions(t *testing.T) {
	ctx := context.Background()
	testLogger, _ := logger.NewForTest()
	store, err := filesystem.New(testLogger, "http://localhost", map[string]string{"directory": t.TempDir()}, nil)
	require.NoError(t, err)

	put := func(path string, data []byte) {
		require.NoError(t, store.UploadObject(ctx, path, bytes.NewReader(data), objectstore.WithIfAbsent()))
	}

	end, err := FollowExtensions(ctx, store, testLogID, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(0), end, "an empty log's head is zero")

	missing, err := ReadExtension(ctx, store, testLogID, 0)
	require.NoError(t, err)
	assert.Nil(t, missing)

	// A chain 0 → 4 → 9 → 10.
	for _, e := range []*Extension{testExtension(0, 4), testExtension(4, 5), testExtension(9, 1)} {
		data, mErr := e.Marshal()
		require.NoError(t, mErr)
		put(ExtensionPath(testLogID, e.From), data)
	}

	for from, want := range map[int64]int64{0: 10, 4: 10, 9: 10, 10: 10} {
		end, err = FollowExtensions(ctx, store, testLogID, from)
		require.NoError(t, err)
		assert.Equal(t, want, end, "from %d", from)
	}

	read, err := ReadExtension(ctx, store, testLogID, 4)
	require.NoError(t, err)
	assert.Equal(t, testExtension(4, 5), read)

	// A record at the wrong path, or of another log, is refused.
	moved, err := testExtension(20, 1).Marshal()
	require.NoError(t, err)
	put(ExtensionPath(testLogID, 10), moved)

	_, err = ReadExtension(ctx, store, testLogID, 10)
	assert.ErrorIs(t, err, ErrMalformedExtension)
	_, err = FollowExtensions(ctx, store, testLogID, 0)
	assert.ErrorIs(t, err, ErrMalformedExtension)

	other := testExtension(0, 1)
	other.Origin = Origin("other-log")
	otherData, err := other.Marshal()
	require.NoError(t, err)
	put(ExtensionPath("another", 0), otherData)
	_, err = ReadExtension(ctx, store, "another", 0)
	assert.ErrorIs(t, err, ErrMalformedExtension)
}
