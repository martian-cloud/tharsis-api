// Package audittlog holds the formats of the Tharsis verifiable audit log that the API server, the proof API and
// verifiers share: object store paths, the C2SP checkpoint note, signer key names, reading tiles from an object
// store, and extending and checking the Merkle tree. The tree is built on golang.org/x/mod/sumdb/tlog, whose
// hashing and proofs are RFC 6962 / RFC 9162; tiles follow the C2SP tlog-tiles hash-tile layout. Entry bundles
// aren't stored: each leaf is SHA-256(0x00 || event_hash), where event_hash is SHA-256 of the event's canonical
// bytes, which clients already hold.
package audittlog

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/mod/sumdb/tlog"
)

const (
	// TileHeight is the tile height: each tile holds 2^8 = 256 hashes, as in C2SP tlog-tiles.
	TileHeight = 8

	// namePrefix starts every checkpoint origin and signer key name. It is a constant, never configuration:
	// verifier caches are keyed by origin, so it can never change.
	namePrefix = "tharsis-audit"

	// objectPrefix starts every audit object's key in the object store, so bucket policies can match audit
	// objects without affecting anything else in the bucket.
	objectPrefix = "audit/logs/"
)

// Origin returns the checkpoint origin of a log: the first line of every checkpoint it signs. The log ID makes it
// unique, and it never changes for the life of the log.
func Origin(logID string) string {
	return namePrefix + "/log/" + logID
}

// KeyName returns the signed-note key name of a checkpoint signing key, from its asym_signing_keys row ID.
// Verifiers look keys up by name and key hash, and the key hash covers the public key, so a name only needs to be
// stable for its key.
func KeyName(keyID string) string {
	return namePrefix + "/key/" + keyID
}

// TilePath returns the object key of a hash tile of the log: audit/logs/<log_id>/tile/<L>/<N>[.p/<W>]. N is
// written in the C2SP form, as zero-padded groups of three digits with every group but the last prefixed by x
// (1234067 is x001/x234/067), and a partial tile of width W < 256 adds .p/<W>. This is Go's checksum database
// layout without its height segment.
func TilePath(logID string, t tlog.Tile) string {
	n := t.N
	nStr := fmt.Sprintf("%03d", n%1000)
	for n >= 1000 {
		n /= 1000
		nStr = fmt.Sprintf("x%03d/%s", n%1000, nStr)
	}

	var partial string
	if t.W != 1<<t.H {
		partial = fmt.Sprintf(".p/%d", t.W)
	}

	return fmt.Sprintf("%s%s/tile/%d/%s%s", objectPrefix, logID, t.L, nStr, partial)
}

// CheckpointPath returns the object key of the log's archived checkpoint at a tree size:
// audit/logs/<log_id>/checkpoints/<size>. Archived checkpoints are written once and never replaced.
func CheckpointPath(logID string, size int64) string {
	return fmt.Sprintf("%s%s/checkpoints/%d", objectPrefix, logID, size)
}

// ExtensionPath returns the object key of the log's extension record of the tree of size from:
// audit/logs/<log_id>/extensions/<from>. Extension records are written once and never replaced; see Extension.
func ExtensionPath(logID string, from int64) string {
	return fmt.Sprintf("%s%s/extensions/%d", objectPrefix, logID, from)
}

// isValidName reports whether s can be a checkpoint origin or note key name: non-empty, with no Unicode space or
// plus sign.
func isValidName(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r == '+' || unicode.IsSpace(r) })
}
