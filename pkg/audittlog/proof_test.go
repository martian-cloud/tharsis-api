package audittlog

import (
	"context"
	stderrors "errors"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/tlog"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/filesystem"
)

func TestCompactRange(t *testing.T) {
	assert.Empty(t, CompactRange(5, 5))
	assert.Equal(t, []RangeNode{{Level: 2, Index: 0}, {Level: 1, Index: 2}}, CompactRange(0, 6))
	assert.Equal(t, []RangeNode{{Level: 0, Index: 5}, {Level: 1, Index: 3}}, CompactRange(5, 8))
	assert.Equal(t, []RangeNode{{Level: 0, Index: 3}, {Level: 2, Index: 1}, {Level: 3, Index: 1}, {Level: 0, Index: 16}}, CompactRange(3, 17))

	// Every decomposition is contiguous, aligned and covers exactly the range.
	for range 500 {
		begin := rand.Int64N(5000)
		end := begin + rand.Int64N(5000)
		position := begin
		for _, node := range CompactRange(begin, end) {
			size := int64(1) << node.Level
			assert.Equal(t, position, node.Index*size, "contiguous and aligned")
			position += size
		}
		assert.Equal(t, end, position)
	}
}

func TestRangeRootMatchesTreeHash(t *testing.T) {
	const maxSize = 3000
	all := eventHashes(maxSize)
	reference := newReferenceTree(t, all)

	leafHashes := make([]tlog.Hash, maxSize)
	for i, h := range all {
		leafHashes[i] = tlog.RecordHash(h)
	}

	check := func(start, end, size int64) {
		t.Helper()
		left, err := ReadCompactRange(0, start, reference)
		require.NoError(t, err)
		right, err := ReadCompactRange(end, size, reference)
		require.NoError(t, err)

		root, err := RangeRoot(start, end, size, left, leafHashes[start:end], right)
		require.NoError(t, err, "[%d, %d) of %d", start, end, size)

		want, err := tlog.TreeHash(size, reference)
		require.NoError(t, err)
		require.Equal(t, want, root, "[%d, %d) of %d", start, end, size)
	}

	for _, c := range [][3]int64{{0, 1, 1}, {0, 0, 1}, {1, 1, 1}, {0, 256, 256}, {255, 257, 300}, {0, 3000, 3000}, {1024, 2048, 3000}, {7, 7, 13}} {
		check(c[0], c[1], c[2])
	}
	for range 300 {
		size := 1 + rand.Int64N(maxSize)
		start := rand.Int64N(size + 1)
		end := start + rand.Int64N(size-start+1)
		check(start, end, size)
	}

	// A changed leaf or proof hash changes the root.
	left, err := ReadCompactRange(0, 100, reference)
	require.NoError(t, err)
	right, err := ReadCompactRange(200, 300, reference)
	require.NoError(t, err)
	want, err := tlog.TreeHash(300, reference)
	require.NoError(t, err)

	leaves := append([]tlog.Hash(nil), leafHashes[100:200]...)
	leaves[50] = tlog.RecordHash([]byte("forged"))
	root, err := RangeRoot(100, 200, 300, left, leaves, right)
	require.NoError(t, err)
	assert.NotEqual(t, want, root)

	badRight := append([]tlog.Hash(nil), right...)
	badRight[0][0] ^= 1
	root, err = RangeRoot(100, 200, 300, left, leafHashes[100:200], badRight)
	require.NoError(t, err)
	assert.NotEqual(t, want, root)

	// Wrong counts are rejected rather than folded into some root.
	_, err = RangeRoot(100, 200, 300, left[1:], leafHashes[100:200], right)
	assert.Error(t, err)
	_, err = RangeRoot(100, 200, 300, left, leafHashes[100:199], right)
	assert.Error(t, err)
	_, err = RangeRoot(100, 200, 300, left, leafHashes[100:200], append(right, right[0]))
	assert.Error(t, err)
	_, err = RangeRoot(10, 5, 300, nil, nil, nil)
	assert.Error(t, err)
}

func TestTileCacheServesOnlyVerifiedFullTiles(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := filesystem.New(testLogger, "http://localhost", map[string]string{"directory": t.TempDir()}, nil)
	require.NoError(t, err)
	ctx := context.Background()

	all := eventHashes(600)
	root, tiles, err := ExtendTree(tlog.Tree{}, nil, all)
	require.NoError(t, err)
	for _, tile := range tiles {
		require.NoError(t, store.UploadObject(ctx, TilePath(testLogID, tile.Tile), bytesReader(tile.Data)))
	}
	tree := tlog.Tree{N: 600, Hash: root}

	cache := NewTileCache(10)
	reader := tlog.TileHashReader(tree, NewObjectStoreTileReader(ctx, store, testLogID, WithFullTileCache(cache)))
	_, err = tlog.ProveRecord(600, 10, reader)
	require.NoError(t, err)

	cache.mu.Lock()
	cached := len(cache.entries)
	for path := range cache.entries {
		assert.NotContains(t, path, ".p/", "partial tiles aren't shared")
	}
	cache.mu.Unlock()
	assert.Positive(t, cached)

	// A later reader is served from the cache even once the store copy is gone.
	full := TilePath(testLogID, tlog.Tile{H: 8, L: 0, N: 0, W: 256})
	require.NoError(t, store.DeleteObjects(ctx, []string{full}))
	reader = tlog.TileHashReader(tree, NewObjectStoreTileReader(ctx, store, testLogID, WithFullTileCache(cache)))
	_, err = tlog.ProveRecord(600, 10, reader)
	require.NoError(t, err)

	// The cache stays bounded.
	small := NewTileCache(2)
	for i := range 5 {
		small.Put(string(rune('a'+i)), nil)
	}
	assert.Len(t, small.entries, 2)
}

func TestObjectStoreTileReaderErrors(t *testing.T) {
	ctx := context.Background()
	tile := tlog.Tile{H: TileHeight, L: 0, N: 0, W: 1}

	// A missing tile is a tree that doesn't match what was published, which callers refuse.
	_, err := NewObjectStoreTileReader(ctx, failingStore{err: te.New("missing", te.WithErrorCode(te.ENotFound))}, "log").ReadTiles([]tlog.Tile{tile})
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrTileRead)

	// Any other failure is the store's, which callers retry.
	_, err = NewObjectStoreTileReader(ctx, failingStore{err: stderrors.New("service unavailable")}, "log").ReadTiles([]tlog.Tile{tile})
	assert.ErrorIs(t, err, ErrTileRead)
}

// failingStore fails every read.
type failingStore struct {
	objectstore.ObjectStore
	err error
}

func (f failingStore) GetObjectStream(context.Context, string, *objectstore.DownloadOptions) (*objectstore.GetObjectStreamOutput, error) {
	return nil, f.err
}
