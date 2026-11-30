package audittlog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/mod/sumdb/tlog"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

// ErrTileRead marks a failure to read a tile from the object store, as opposed to a tile that is missing or was
// read and is wrong. Callers that treat bad tile contents as an incident can retry a read failure instead.
var ErrTileRead = errors.New("failed to read tile")

// TileData is a tile with its contents, ready to upload to TilePath.
type TileData struct {
	Data []byte
	Tile tlog.Tile
}

// ObjectStoreTileReader reads a log's tiles from an object store, implementing tlog.TileReader. Wrap it with
// tlog.TileHashReader, which checks every tile it reads against a signed tree, before trusting any hash.
//
// It caches every tile it reads, partial ones included, so use one reader per tree: a partial tile at a given
// path never changes, but which partial tiles a tree needs does. tlog.TileReader methods take no context, so the
// reader keeps the one it was created with.
type ObjectStoreTileReader struct {
	ctx   context.Context
	store objectstore.ObjectStore
	cache map[string][]byte
	// fullTiles, when set, is shared across readers and holds full tiles, which never change.
	fullTiles *TileCache
	logID     string
	mu        sync.Mutex
}

var _ tlog.TileReader = (*ObjectStoreTileReader)(nil)

// TileReaderOption configures an ObjectStoreTileReader.
type TileReaderOption func(*ObjectStoreTileReader)

// WithFullTileCache shares a cache of full tiles across readers. Only full tiles go in it: a full tile at a path
// never changes, while which partial tiles a tree needs depends on its size.
func WithFullTileCache(cache *TileCache) TileReaderOption {
	return func(r *ObjectStoreTileReader) {
		r.fullTiles = cache
	}
}

// NewObjectStoreTileReader returns a tile reader for the log's tiles in store, using ctx for every read.
func NewObjectStoreTileReader(ctx context.Context, store objectstore.ObjectStore, logID string, opts ...TileReaderOption) *ObjectStoreTileReader {
	r := &ObjectStoreTileReader{ctx: ctx, store: store, logID: logID, cache: map[string][]byte{}}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Height returns TileHeight.
func (r *ObjectStoreTileReader) Height() int {
	return TileHeight
}

// ReadTiles reads the tiles' contents, from the cache when it has them.
func (r *ObjectStoreTileReader) ReadTiles(tiles []tlog.Tile) ([][]byte, error) {
	data := make([][]byte, len(tiles))
	for i, t := range tiles {
		path := TilePath(r.logID, t)

		r.mu.Lock()
		cached, ok := r.cache[path]
		r.mu.Unlock()
		if ok {
			data[i] = cached
			continue
		}

		full := t.W == 1<<t.H
		if full && r.fullTiles != nil {
			if cached, ok = r.fullTiles.Get(path); ok {
				data[i] = cached
				continue
			}
		}

		tileData, err := ReadObject(r.ctx, r.store, path)
		if err != nil {
			if te.ErrorCode(err) == te.ENotFound {
				// A missing tile is a tree that doesn't match what was published, not a store failure.
				return nil, fmt.Errorf("tile %s is missing: %w", path, err)
			}
			return nil, fmt.Errorf("%w %s: %w", ErrTileRead, path, err)
		}
		if len(tileData) != t.W*tlog.HashSize {
			return nil, fmt.Errorf("tile %s has %d bytes, expected %d", path, len(tileData), t.W*tlog.HashSize)
		}

		r.mu.Lock()
		r.cache[path] = tileData
		r.mu.Unlock()
		data[i] = tileData
	}

	return data, nil
}

// SaveTiles is called by tlog.TileHashReader with tiles it has verified against the tree's root. Full ones go in
// the shared cache, so a tile there was checked against a signed root before any reader trusts it from memory.
// ReadTiles already caches every tile in this reader.
func (r *ObjectStoreTileReader) SaveTiles(tiles []tlog.Tile, data [][]byte) {
	if r.fullTiles == nil {
		return
	}
	for i, t := range tiles {
		if t.W == 1<<t.H {
			r.fullTiles.Put(TilePath(r.logID, t), data[i])
		}
	}
}

// BoundedCache is a bounded in-memory cache, safe for concurrent use, for values that never change once written
// at their key, such as full tiles and archived checkpoints. When it is full, an arbitrary entry is evicted: a
// stale entry is impossible, so any eviction order is correct.
type BoundedCache[V any] struct {
	entries    map[string]V
	maxEntries int
	mu         sync.Mutex
}

// NewBoundedCache returns a cache of at most maxEntries values.
func NewBoundedCache[V any](maxEntries int) *BoundedCache[V] {
	return &BoundedCache[V]{entries: make(map[string]V, maxEntries), maxEntries: maxEntries}
}

// Get returns the value cached at key.
func (c *BoundedCache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.entries[key]
	return value, ok
}

// Put caches value at key, unless the key is already cached.
func (c *BoundedCache[V]) Put(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; ok {
		return
	}
	if len(c.entries) >= c.maxEntries {
		for evicted := range c.entries {
			delete(c.entries, evicted)
			break
		}
	}
	c.entries[key] = value
}

// TileCache is a bounded cache of full tiles, keyed by tile path.
type TileCache = BoundedCache[[]byte]

// NewTileCache returns a cache of at most maxEntries tiles. A full tile is 8 KiB.
func NewTileCache(maxEntries int) *TileCache {
	return NewBoundedCache[[]byte](maxEntries)
}

// ExtendTree appends leaves to a signed tree and returns the new root and the tiles to publish for it, the tiles
// tlog.NewTiles names for growing from old.N to the new size. Each element of eventHashes is the event_hash
// (SHA-256 of the event's canonical bytes) of the next position, so the leaf is tlog.RecordHash(event_hash) =
// SHA-256(0x00 || event_hash).
//
// Every hash below old.N is read through tlog.TileHashReader(old, oldTiles), so a tile that doesn't match the
// previously signed root fails the call instead of being built on. With an empty old tree, oldTiles may be nil.
func ExtendTree(old tlog.Tree, oldTiles tlog.TileReader, eventHashes [][]byte) (tlog.Hash, []TileData, error) {
	newSize := old.N + int64(len(eventHashes))
	if len(eventHashes) == 0 {
		return old.Hash, nil, nil
	}

	var oldReader tlog.HashReader
	if old.N > 0 {
		if oldTiles == nil {
			return tlog.Hash{}, nil, errors.New("a tile reader is required to extend a non-empty tree")
		}
		oldReader = tlog.TileHashReader(old, oldTiles)
	}

	// Stored hashes are numbered in the order they are produced, so the hashes this call produces are the ones
	// from StoredHashCount(old.N) on, in order.
	oldCount := tlog.StoredHashCount(old.N)
	var newHashes []tlog.Hash

	overlay := tlog.HashReaderFunc(func(indexes []int64) ([]tlog.Hash, error) {
		hashes := make([]tlog.Hash, len(indexes))
		var oldIndexes []int64
		var oldPositions []int
		for i, index := range indexes {
			if index < oldCount {
				oldIndexes = append(oldIndexes, index)
				oldPositions = append(oldPositions, i)
				continue
			}
			j := index - oldCount
			if j >= int64(len(newHashes)) {
				return nil, fmt.Errorf("stored hash %d not computed yet", index)
			}
			hashes[i] = newHashes[j]
		}

		if len(oldIndexes) > 0 {
			if oldReader == nil {
				return nil, fmt.Errorf("stored hash %d is outside an empty tree", oldIndexes[0])
			}
			oldHashes, err := oldReader.ReadHashes(oldIndexes)
			if err != nil {
				return nil, err
			}
			for k, position := range oldPositions {
				hashes[position] = oldHashes[k]
			}
		}

		return hashes, nil
	})

	for i, eventHash := range eventHashes {
		if len(eventHash) != tlog.HashSize {
			return tlog.Hash{}, nil, fmt.Errorf("event hash at position %d has %d bytes", old.N+int64(i), len(eventHash))
		}
		stored, err := tlog.StoredHashes(old.N+int64(i), eventHash, overlay)
		if err != nil {
			return tlog.Hash{}, nil, fmt.Errorf("failed to compute stored hashes for position %d: %w", old.N+int64(i), err)
		}
		newHashes = append(newHashes, stored...)
	}

	root, err := tlog.TreeHash(newSize, overlay)
	if err != nil {
		return tlog.Hash{}, nil, fmt.Errorf("failed to compute tree hash: %w", err)
	}

	newTiles := tlog.NewTiles(TileHeight, old.N, newSize)
	tiles := make([]TileData, len(newTiles))
	for i, t := range newTiles {
		data, rErr := tlog.ReadTileData(t, overlay)
		if rErr != nil {
			return tlog.Hash{}, nil, fmt.Errorf("failed to build tile %v: %w", t, rErr)
		}
		tiles[i] = TileData{Tile: t, Data: data}
	}

	return root, tiles, nil
}

// CheckExtension checks published tiles independently of how they were built: every hash is read through
// tlog.TileHashReader(new, tiles), so the tiles must hash to the new root. It checks that the leaves from old.N to
// new.N are exactly RecordHash of eventHashes, in order, and, when old is non-empty, that the new tree is
// consistent with the old one, which is the check a verifier holding the old checkpoint runs.
//
// Pass a fresh reader that hasn't cached the tiles being checked, so they are read back from the store.
func CheckExtension(old, newTree tlog.Tree, tiles tlog.TileReader, eventHashes [][]byte) error {
	if newTree.N != old.N+int64(len(eventHashes)) {
		return fmt.Errorf("new tree size %d doesn't cover %d leaves after %d", newTree.N, len(eventHashes), old.N)
	}

	reader := tlog.TileHashReader(newTree, tiles)

	if len(eventHashes) > 0 {
		indexes := make([]int64, len(eventHashes))
		for i := range eventHashes {
			indexes[i] = tlog.StoredHashIndex(0, old.N+int64(i))
		}
		leaves, err := reader.ReadHashes(indexes)
		if err != nil {
			return fmt.Errorf("failed to read published leaves: %w", err)
		}
		for i, eventHash := range eventHashes {
			if leaves[i] != tlog.RecordHash(eventHash) {
				return fmt.Errorf("published leaf at position %d doesn't match its event hash", old.N+int64(i))
			}
		}
	}

	root, err := tlog.TreeHash(newTree.N, reader)
	if err != nil {
		return fmt.Errorf("failed to compute published tree hash: %w", err)
	}
	if root != newTree.Hash {
		return errors.New("published tiles don't hash to the new root")
	}

	if old.N > 0 && old.N < newTree.N {
		proof, pErr := tlog.ProveTree(newTree.N, old.N, reader)
		if pErr != nil {
			return fmt.Errorf("failed to build consistency proof: %w", pErr)
		}
		if cErr := tlog.CheckTree(proof, newTree.N, newTree.Hash, old.N, old.Hash); cErr != nil {
			return fmt.Errorf("new tree isn't consistent with the previous checkpoint: %w", cErr)
		}
	}

	return nil
}

// ReadObject reads a whole object from the store.
func ReadObject(ctx context.Context, store objectstore.ObjectStore, key string) ([]byte, error) {
	output, err := store.GetObjectStream(ctx, key, nil)
	if err != nil {
		return nil, err
	}
	defer output.Body.Close()

	var buf bytes.Buffer
	if _, err = io.Copy(&buf, output.Body); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}
