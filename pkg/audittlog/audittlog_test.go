package audittlog

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/filesystem"
)

const testLogID = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"

func TestTilePath(t *testing.T) {
	tests := []struct {
		tile tlog.Tile
		want string
	}{
		{tlog.Tile{H: 8, L: 0, N: 0, W: 256}, "audit/logs/" + testLogID + "/tile/0/000"},
		{tlog.Tile{H: 8, L: 0, N: 0, W: 1}, "audit/logs/" + testLogID + "/tile/0/000.p/1"},
		{tlog.Tile{H: 8, L: 1, N: 999, W: 256}, "audit/logs/" + testLogID + "/tile/1/999"},
		{tlog.Tile{H: 8, L: 2, N: 1000, W: 256}, "audit/logs/" + testLogID + "/tile/2/x001/000"},
		{tlog.Tile{H: 8, L: 0, N: 1234067, W: 8}, "audit/logs/" + testLogID + "/tile/0/x001/x234/067.p/8"},
	}
	for _, test := range tests {
		assert.Equal(t, test.want, TilePath(testLogID, test.tile))
	}

	// The path is Go's checksum database path without its height segment.
	for _, tile := range []tlog.Tile{{H: 8, L: 3, N: 123456789, W: 17}, {H: 8, L: 0, N: 42, W: 256}} {
		goPath := strings.TrimPrefix(tile.Path(), "tile/8/")
		assert.Equal(t, "audit/logs/"+testLogID+"/tile/"+goPath, TilePath(testLogID, tile))
	}
}

func TestPaths(t *testing.T) {
	assert.Equal(t, "tharsis-audit/log/"+testLogID, Origin(testLogID))
	assert.Equal(t, "tharsis-audit/key/abc", KeyName("abc"))
	assert.Equal(t, "audit/logs/"+testLogID+"/checkpoints/18234", CheckpointPath(testLogID, 18234))
	assert.Equal(t, "audit/logs/"+testLogID+"/extensions/18234", ExtensionPath(testLogID, 18234))
}

func TestCheckpointRoundTrip(t *testing.T) {
	checkpoint := &Checkpoint{
		Origin:    Origin(testLogID),
		Size:      18234,
		Root:      tlog.RecordHash([]byte("root")),
		Timestamp: time.UnixMilli(1793577600123).UTC(),
	}

	text, err := checkpoint.Format()
	require.NoError(t, err)

	lines := strings.Split(text, "\n")
	require.Len(t, lines, 5)
	assert.Equal(t, Origin(testLogID), lines[0])
	assert.Equal(t, "18234", lines[1])
	assert.Equal(t, "timestamp 1793577600123", lines[3])
	assert.Equal(t, "", lines[4])

	parsed, err := ParseCheckpoint(text)
	require.NoError(t, err)
	assert.Equal(t, checkpoint, parsed)
	assert.True(t, checkpoint.SameTree(parsed))
}

func TestParseCheckpointRejectsMalformed(t *testing.T) {
	root := "q6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bo="
	valid := "tharsis-audit/log/x\n10\n" + root + "\ntimestamp 5\n"
	_, err := ParseCheckpoint(valid)
	require.NoError(t, err)

	// Other extension lines are allowed alongside the timestamp.
	_, err = ParseCheckpoint("tharsis-audit/log/x\n10\n" + root + "\nother extension\ntimestamp 5\n")
	require.NoError(t, err)

	tests := map[string]string{
		"no trailing newline":    strings.TrimSuffix(valid, "\n"),
		"too few lines":          "tharsis-audit/log/x\n10\n" + root + "\n",
		"origin with a space":    "bad origin\n10\n" + root + "\ntimestamp 5\n",
		"origin with a plus":     "bad+origin\n10\n" + root + "\ntimestamp 5\n",
		"empty origin":           "\n10\n" + root + "\ntimestamp 5\n",
		"size leading zero":      "tharsis-audit/log/x\n010\n" + root + "\ntimestamp 5\n",
		"size sign":              "tharsis-audit/log/x\n+10\n" + root + "\ntimestamp 5\n",
		"size negative":          "tharsis-audit/log/x\n-10\n" + root + "\ntimestamp 5\n",
		"size overflow":          "tharsis-audit/log/x\n99999999999999999999\n" + root + "\ntimestamp 5\n",
		"short root":             "tharsis-audit/log/x\n10\nq6Gk0b==\ntimestamp 5\n",
		"root not base64":        "tharsis-audit/log/x\n10\n!!!!\ntimestamp 5\n",
		"root non-canonical":     "tharsis-audit/log/x\n10\nq6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bq6Gk0bp=\ntimestamp 5\n",
		"missing timestamp":      "tharsis-audit/log/x\n10\n" + root + "\nother\n",
		"duplicate timestamp":    "tharsis-audit/log/x\n10\n" + root + "\ntimestamp 5\ntimestamp 6\n",
		"timestamp leading zero": "tharsis-audit/log/x\n10\n" + root + "\ntimestamp 05\n",
		"timestamp not decimal":  "tharsis-audit/log/x\n10\n" + root + "\ntimestamp 5ms\n",
		"blank extension line":   "tharsis-audit/log/x\n10\n" + root + "\n\ntimestamp 5\n",
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCheckpoint(text)
			assert.Error(t, err)
		})
	}
}

func TestSignAndOpenCheckpoint(t *testing.T) {
	skey, vkey, err := note.GenerateKey(rand.Reader, KeyName("key-1"))
	require.NoError(t, err)
	signer, err := note.NewSigner(skey)
	require.NoError(t, err)
	verifier, err := note.NewVerifier(vkey)
	require.NoError(t, err)

	checkpoint := &Checkpoint{Origin: Origin(testLogID), Size: 3, Root: tlog.RecordHash([]byte("r")), Timestamp: time.UnixMilli(1000).UTC()}

	signed, err := SignCheckpoint(checkpoint, signer)
	require.NoError(t, err)
	assert.Contains(t, string(signed), "\n— "+KeyName("key-1")+" ")

	opened, err := OpenCheckpoint(signed, note.VerifierList(verifier))
	require.NoError(t, err)
	assert.Equal(t, checkpoint, opened)

	// Another key can't verify it.
	_, otherVkey, err := note.GenerateKey(rand.Reader, KeyName("key-2"))
	require.NoError(t, err)
	other, err := note.NewVerifier(otherVkey)
	require.NoError(t, err)
	_, err = OpenCheckpoint(signed, note.VerifierList(other))
	assert.Error(t, err)

	// A changed body doesn't verify.
	tampered := bytes.Replace(signed, []byte("\n3\n"), []byte("\n4\n"), 1)
	_, err = OpenCheckpoint(tampered, note.VerifierList(verifier))
	assert.Error(t, err)

	// OpenLogCheckpoint also checks the log and size it was read for.
	opened, err = OpenLogCheckpoint(signed, note.VerifierList(verifier), testLogID, 3)
	require.NoError(t, err)
	assert.Equal(t, checkpoint, opened)
	_, err = OpenLogCheckpoint(signed, note.VerifierList(verifier), "other-log", 3)
	assert.ErrorContains(t, err, "checkpoint names size 3")
	_, err = OpenLogCheckpoint(signed, note.VerifierList(verifier), testLogID, 4)
	assert.ErrorContains(t, err, "checkpoint names size 3")
	_, err = OpenLogCheckpoint(signed, note.VerifierList(other), testLogID, 3)
	assert.Error(t, err)
}

// memTiles is a tile store held in memory, keyed by path, implementing tlog.TileReader.
type memTiles map[string][]byte

func (m memTiles) Height() int { return TileHeight }

func (m memTiles) ReadTiles(tiles []tlog.Tile) ([][]byte, error) {
	data := make([][]byte, len(tiles))
	for i, t := range tiles {
		d, ok := m[TilePath(testLogID, t)]
		if !ok {
			return nil, assert.AnError
		}
		data[i] = d
	}
	return data, nil
}

func (m memTiles) SaveTiles([]tlog.Tile, [][]byte) {}

func (m memTiles) put(tiles []TileData) {
	for _, t := range tiles {
		m[TilePath(testLogID, t.Tile)] = t.Data
	}
}

// eventHashes returns n deterministic event hashes.
func eventHashes(n int) [][]byte {
	hashes := make([][]byte, n)
	for i := range hashes {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(i))
		sum := sha256.Sum256(b[:])
		hashes[i] = sum[:]
	}
	return hashes
}

// referenceTree computes every stored hash of a log naively, in memory.
type referenceTree struct {
	stored []tlog.Hash
}

func (r *referenceTree) ReadHashes(indexes []int64) ([]tlog.Hash, error) {
	out := make([]tlog.Hash, len(indexes))
	for i, index := range indexes {
		out[i] = r.stored[index]
	}
	return out, nil
}

func newReferenceTree(t *testing.T, hashes [][]byte) *referenceTree {
	r := &referenceTree{}
	for n, h := range hashes {
		stored, err := tlog.StoredHashes(int64(n), h, r)
		require.NoError(t, err)
		r.stored = append(r.stored, stored...)
	}
	return r
}

func TestExtendTreeMatchesReference(t *testing.T) {
	// Steps cross every kind of tile boundary: the first leaf, a tile filling exactly, a new tile, a level-1
	// tile filling, a level-2 tile, and a no-op.
	sizes := []int64{1, 2, 255, 256, 257, 300, 511, 512, 513, 1000, 65535, 65537, 65537, 70000}
	all := eventHashes(int(sizes[len(sizes)-1]))
	reference := newReferenceTree(t, all)

	tiles := memTiles{}
	old := tlog.Tree{}
	for _, size := range sizes {
		leaves := all[old.N:size]

		root, newTiles, err := ExtendTree(old, tiles, leaves)
		require.NoError(t, err, "extending %d to %d", old.N, size)

		want, err := tlog.TreeHash(size, reference)
		require.NoError(t, err)
		require.Equal(t, want, root, "root at size %d", size)

		expected := tlog.NewTiles(TileHeight, old.N, size)
		require.Len(t, newTiles, len(expected))
		for i, tile := range newTiles {
			assert.Equal(t, expected[i], tile.Tile)
			wantData, rErr := tlog.ReadTileData(tile.Tile, reference)
			require.NoError(t, rErr)
			assert.Equal(t, wantData, tile.Data, "tile %v", tile.Tile)
		}

		tiles.put(newTiles)
		newTree := tlog.Tree{N: size, Hash: root}
		require.NoError(t, CheckExtension(old, newTree, tiles, leaves), "checking %d to %d", old.N, size)

		old = newTree
	}
}

func TestExtendTreeRejectsTamperedTiles(t *testing.T) {
	all := eventHashes(600)
	tiles := memTiles{}

	root, newTiles, err := ExtendTree(tlog.Tree{}, nil, all[:300])
	require.NoError(t, err)
	tiles.put(newTiles)
	old := tlog.Tree{N: 300, Hash: root}

	// Change a leaf in the partial tile the next extension must read.
	path := TilePath(testLogID, tlog.Tile{H: 8, L: 0, N: 1, W: 44})
	tampered := bytes.Clone(tiles[path])
	tampered[0] ^= 1
	tiles[path] = tampered

	_, _, err = ExtendTree(old, tiles, all[300:600])
	assert.Error(t, err, "building on a tile that doesn't match the signed root must fail")

	assert.Error(t, CheckExtension(tlog.Tree{}, old, tiles, all[:300]))
}

func TestCheckExtensionRejectsWrongLeaves(t *testing.T) {
	all := eventHashes(10)
	tiles := memTiles{}
	root, newTiles, err := ExtendTree(tlog.Tree{}, nil, all)
	require.NoError(t, err)
	tiles.put(newTiles)

	wrong := eventHashes(11)[1:]
	assert.Error(t, CheckExtension(tlog.Tree{}, tlog.Tree{N: 10, Hash: root}, tiles, wrong))
	assert.Error(t, CheckExtension(tlog.Tree{}, tlog.Tree{N: 10, Hash: tlog.RecordHash([]byte("x"))}, tiles, all))
	assert.Error(t, CheckExtension(tlog.Tree{}, tlog.Tree{N: 10, Hash: root}, tiles, all[:9]))
}

func TestCheckExtensionRejectsInconsistentTree(t *testing.T) {
	all := eventHashes(20)
	tiles := memTiles{}
	root, newTiles, err := ExtendTree(tlog.Tree{}, nil, all[:20])
	require.NoError(t, err)
	tiles.put(newTiles)

	// An "old" checkpoint for a different history at size 10 isn't consistent with the published tree.
	otherRoot, _, err := ExtendTree(tlog.Tree{}, nil, eventHashes(30)[20:30])
	require.NoError(t, err)

	err = CheckExtension(tlog.Tree{N: 10, Hash: otherRoot}, tlog.Tree{N: 20, Hash: root}, tiles, all[10:20])
	assert.ErrorContains(t, err, "consistent")
}

func TestObjectStoreTileReader(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	store, err := filesystem.New(testLogger, "http://localhost", map[string]string{"directory": t.TempDir()}, nil)
	require.NoError(t, err)
	ctx := t.Context()

	all := eventHashes(700)
	old := tlog.Tree{}
	for _, size := range []int64{100, 256, 700} {
		reader := NewObjectStoreTileReader(ctx, store, testLogID)
		root, newTiles, eErr := ExtendTree(old, reader, all[old.N:size])
		require.NoError(t, eErr)

		for _, tile := range newTiles {
			require.NoError(t, store.UploadObject(ctx, TilePath(testLogID, tile.Tile), bytes.NewReader(tile.Data), objectstore.WithIfAbsent()))
		}

		newTree := tlog.Tree{N: size, Hash: root}
		require.NoError(t, CheckExtension(old, newTree, NewObjectStoreTileReader(ctx, store, testLogID), all[old.N:size]))
		old = newTree
	}

	// A missing tile is an error, not a silent zero hash.
	reader := NewObjectStoreTileReader(ctx, store, testLogID)
	_, err = reader.ReadTiles([]tlog.Tile{{H: 8, L: 0, N: 50, W: 256}})
	assert.Error(t, err)
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
