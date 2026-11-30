package audittlog

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"
)

// timestampPrefix starts the checkpoint's timestamp extension line.
const timestampPrefix = "timestamp "

// Checkpoint is the body of a C2SP checkpoint: the log's origin, its tree size and root hash, and the time at
// which the integrator read the database head it signs.
//
//	tharsis-audit/log/<log_id>
//	18234
//	q6Gk0b...base64 root hash...=
//	timestamp 1793577600000
type Checkpoint struct {
	// Timestamp is the time the signed head was read, kept to Unix millisecond precision.
	Timestamp time.Time
	Origin    string
	Size      int64
	Root      tlog.Hash
}

// Tree returns the tree the checkpoint signs.
func (c *Checkpoint) Tree() tlog.Tree {
	return tlog.Tree{N: c.Size, Hash: c.Root}
}

// SameTree reports whether two checkpoints sign the same tree of the same log, whatever their timestamps.
func (c *Checkpoint) SameTree(other *Checkpoint) bool {
	return c.Origin == other.Origin && c.Size == other.Size && c.Root == other.Root
}

// Format returns the checkpoint body as note text, which always ends with a newline.
func (c *Checkpoint) Format() (string, error) {
	if !isValidName(c.Origin) {
		return "", fmt.Errorf("invalid checkpoint origin %q", c.Origin)
	}
	if c.Size < 0 {
		return "", fmt.Errorf("invalid checkpoint size %d", c.Size)
	}
	ms := c.Timestamp.UnixMilli()
	if ms < 0 {
		return "", fmt.Errorf("invalid checkpoint timestamp %v", c.Timestamp)
	}

	return fmt.Sprintf("%s\n%d\n%s\n%s%d\n", c.Origin, c.Size, base64.StdEncoding.EncodeToString(c.Root[:]),
		timestampPrefix, ms), nil
}

// ParseCheckpoint parses checkpoint note text strictly. The origin must be a valid name, the size and timestamp
// decimal with no sign or leading zeros, and the root the canonical standard base64 of 32 bytes. Extension lines
// may follow the root, and exactly one of them must be the timestamp. The text must end with a newline and
// contain no blank lines.
func ParseCheckpoint(text string) (*Checkpoint, error) {
	if !strings.HasSuffix(text, "\n") {
		return nil, errors.New("malformed checkpoint: missing trailing newline")
	}

	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) < 4 {
		return nil, errors.New("malformed checkpoint: too few lines")
	}

	origin := lines[0]
	if !isValidName(origin) {
		return nil, fmt.Errorf("malformed checkpoint: invalid origin %q", origin)
	}

	size, err := parseDecimal(lines[1])
	if err != nil {
		return nil, fmt.Errorf("malformed checkpoint: invalid size: %w", err)
	}

	rootBytes, err := base64.StdEncoding.Strict().DecodeString(lines[2])
	if err != nil || len(rootBytes) != tlog.HashSize || base64.StdEncoding.EncodeToString(rootBytes) != lines[2] {
		return nil, errors.New("malformed checkpoint: invalid root hash")
	}

	var timestamp *time.Time
	for _, line := range lines[3:] {
		if line == "" {
			return nil, errors.New("malformed checkpoint: blank line")
		}
		if !strings.HasPrefix(line, timestampPrefix) {
			continue
		}
		if timestamp != nil {
			return nil, errors.New("malformed checkpoint: more than one timestamp")
		}
		ms, pErr := parseDecimal(strings.TrimPrefix(line, timestampPrefix))
		if pErr != nil {
			return nil, fmt.Errorf("malformed checkpoint: invalid timestamp: %w", pErr)
		}
		t := time.UnixMilli(ms).UTC()
		timestamp = &t
	}

	if timestamp == nil {
		return nil, errors.New("malformed checkpoint: missing timestamp")
	}

	checkpoint := &Checkpoint{Origin: origin, Size: size, Timestamp: *timestamp}
	copy(checkpoint.Root[:], rootBytes)

	return checkpoint, nil
}

// SignCheckpoint formats the checkpoint and signs it as a signed note.
func SignCheckpoint(checkpoint *Checkpoint, signer note.Signer) ([]byte, error) {
	text, err := checkpoint.Format()
	if err != nil {
		return nil, err
	}

	signed, err := note.Sign(&note.Note{Text: text}, signer)
	if err != nil {
		return nil, fmt.Errorf("failed to sign checkpoint: %w", err)
	}

	return signed, nil
}

// OpenCheckpoint verifies a signed checkpoint note against known keys and parses it. It fails unless at least one
// signature is from a known key and every signature from a known key verifies; signatures from unknown keys are
// ignored, as signed notes allow.
func OpenCheckpoint(signed []byte, verifiers note.Verifiers) (*Checkpoint, error) {
	n, err := note.Open(signed, verifiers)
	if err != nil {
		return nil, fmt.Errorf("failed to verify checkpoint: %w", err)
	}

	return ParseCheckpoint(n.Text)
}

// OpenLogCheckpoint verifies a signed checkpoint read from a log's archive at size, as OpenCheckpoint does, and
// checks that it is that log's checkpoint at that size.
func OpenLogCheckpoint(signed []byte, verifiers note.Verifiers, logID string, size int64) (*Checkpoint, error) {
	checkpoint, err := OpenCheckpoint(signed, verifiers)
	if err != nil {
		return nil, err
	}
	if err = checkpoint.CheckLog(logID, size); err != nil {
		return nil, err
	}
	return checkpoint, nil
}

// CheckLog reports an error unless the checkpoint names the log and size it was read for. A checkpoint stored at
// one log's path and size that names another would let that log's tree stand in for this one.
func (c *Checkpoint) CheckLog(logID string, size int64) error {
	if c.Origin != Origin(logID) || c.Size != size {
		return fmt.Errorf("checkpoint names size %d of %q, not size %d of %q", c.Size, c.Origin, size, Origin(logID))
	}
	return nil
}

// ParseSignedCheckpoint parses a signed checkpoint note without verifying its signatures, for the server's own
// archive, which it wrote create-if-absent. Anything a client receives must go through OpenCheckpoint instead.
func ParseSignedCheckpoint(signed []byte) (*Checkpoint, error) {
	// A signed note is its text, which ends with a newline, then a blank line and the signature lines. Checkpoint
	// text has no blank lines, so the last blank line ends it.
	i := bytes.LastIndex(signed, []byte("\n\n"))
	if i < 0 {
		return nil, errors.New("malformed signed checkpoint: no signatures")
	}
	return ParseCheckpoint(string(signed[:i+1]))
}

// NewVerifierKey returns the signed-note verifier key string (name+hash+key) for a checkpoint signing key, from its
// key row ID and Ed25519 public key. It is what the keys endpoint publishes and what note.NewVerifier parses.
func NewVerifierKey(keyID string, publicKey ed25519.PublicKey) (string, error) {
	return note.NewEd25519VerifierKey(KeyName(keyID), publicKey)
}

// parseDecimal parses a non-negative int64 with no sign or leading zeros.
func parseDecimal(s string) (int64, error) {
	if s == "" || (len(s) > 1 && s[0] == '0') || strings.TrimLeft(s, "0123456789") != "" {
		return 0, fmt.Errorf("%q is not a canonical decimal", s)
	}
	return strconv.ParseInt(s, 10, 64)
}
