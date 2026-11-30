package audittlog

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/mod/sumdb/tlog"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

// extensionFormat is the first line of every extension record.
const extensionFormat = "tharsis-audit/extension/v1"

// ErrMalformedExtension marks an extension record in the store that doesn't parse, or isn't the record of the
// log and tree size at its path. The server writes records create-if-absent, so one is tampering or corruption.
var ErrMalformedExtension = errors.New("malformed extension record")

// Extension is a write-once record of one extension of a log's tree: the event hashes appended to the tree of
// size From, and the timestamp of the checkpoint that signs the result. The integrator writes it create-if-absent
// at ExtensionPath(log, From) before uploading any tile for it, and only then builds the tiles from it. So:
//
//   - a tree size has at most one extension, and the log's history is one chain of them from size 0;
//   - every tile in the store can be rebuilt byte for byte from the chain, even when the database has lost the
//     events' rows;
//   - the end of the chain is the store's exact head, found by following the chain from any size on it, such as
//     the published size a database restore rewinds to.
//
// The record is text then binary:
//
//	tharsis-audit/extension/v1
//	tharsis-audit/log/<log_id>
//	<from>
//	<to>
//	timestamp <unix ms>
//	<blank line>
//	<(to - from) event hashes of 32 bytes each>
type Extension struct {
	// Timestamp is the checkpoint timestamp, kept to Unix millisecond precision.
	Timestamp time.Time
	Origin    string
	// EventHashes are the event_hash of each appended position, in order.
	EventHashes [][]byte
	From        int64
}

// To returns the tree size the extension makes.
func (e *Extension) To() int64 {
	return e.From + int64(len(e.EventHashes))
}

// Marshal returns the record's bytes.
func (e *Extension) Marshal() ([]byte, error) {
	if !isValidName(e.Origin) {
		return nil, fmt.Errorf("invalid extension origin %q", e.Origin)
	}
	if e.From < 0 || len(e.EventHashes) == 0 {
		return nil, fmt.Errorf("invalid extension from %d with %d event hashes", e.From, len(e.EventHashes))
	}
	ms := e.Timestamp.UnixMilli()
	if ms < 0 {
		return nil, fmt.Errorf("invalid extension timestamp %v", e.Timestamp)
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "%s\n%s\n%d\n%d\n%s%d\n\n", extensionFormat, e.Origin, e.From, e.To(), timestampPrefix, ms)
	for i, h := range e.EventHashes {
		if len(h) != tlog.HashSize {
			return nil, fmt.Errorf("event hash at position %d has %d bytes", e.From+int64(i), len(h))
		}
		buf.Write(h)
	}

	return buf.Bytes(), nil
}

// extensionHeader is an extension record's text part.
type extensionHeader struct {
	timestamp time.Time
	origin    string
	from, to  int64
}

// readExtensionHeader reads and parses a record's text part, up to and including its blank line.
func readExtensionHeader(r *bufio.Reader) (*extensionHeader, error) {
	lines := make([]string, 6)
	for i := range lines {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("%w: truncated header", ErrMalformedExtension)
		}
		lines[i] = strings.TrimSuffix(line, "\n")
	}

	if lines[0] != extensionFormat || lines[5] != "" {
		return nil, fmt.Errorf("%w: not a %s record", ErrMalformedExtension, extensionFormat)
	}
	if !isValidName(lines[1]) {
		return nil, fmt.Errorf("%w: invalid origin %q", ErrMalformedExtension, lines[1])
	}

	from, err := parseDecimal(lines[2])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid from: %w", ErrMalformedExtension, err)
	}
	to, err := parseDecimal(lines[3])
	if err != nil || to <= from {
		return nil, fmt.Errorf("%w: invalid to %q", ErrMalformedExtension, lines[3])
	}
	ms, err := parseDecimal(strings.TrimPrefix(lines[4], timestampPrefix))
	if err != nil || !strings.HasPrefix(lines[4], timestampPrefix) {
		return nil, fmt.Errorf("%w: invalid timestamp line %q", ErrMalformedExtension, lines[4])
	}

	return &extensionHeader{origin: lines[1], from: from, to: to, timestamp: time.UnixMilli(ms).UTC()}, nil
}

// parseExtension parses a record strictly: its header must be canonical, and exactly to − from event hashes
// must follow it.
func parseExtension(data []byte) (*Extension, error) {
	r := bufio.NewReader(bytes.NewReader(data))

	header, err := readExtensionHeader(r)
	if err != nil {
		return nil, err
	}

	rest, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}

	count := header.to - header.from
	if int64(len(rest)) != count*tlog.HashSize {
		return nil, fmt.Errorf("%w: %d bytes of event hashes for %d positions", ErrMalformedExtension, len(rest), count)
	}

	hashes := make([][]byte, count)
	for i := range hashes {
		hashes[i] = rest[i*tlog.HashSize : (i+1)*tlog.HashSize]
	}

	return &Extension{Origin: header.origin, From: header.from, Timestamp: header.timestamp, EventHashes: hashes}, nil
}

// ReadExtension reads and parses the log's extension of the tree of size from. It returns nil when there is none,
// and an ErrMalformedExtension error when the record isn't one of that log and size.
func ReadExtension(ctx context.Context, store objectstore.ObjectStore, logID string, from int64) (*Extension, error) {
	data, err := ReadObject(ctx, store, ExtensionPath(logID, from))
	if err != nil {
		if te.ErrorCode(err) == te.ENotFound {
			return nil, nil
		}
		return nil, err
	}

	extension, err := parseExtension(data)
	if err != nil {
		return nil, err
	}
	if extension.Origin != Origin(logID) || extension.From != from {
		return nil, fmt.Errorf("%w: the record at size %d is from %d of %q", ErrMalformedExtension, from, extension.From, extension.Origin)
	}

	return extension, nil
}

// FollowExtensions follows the log's chain of extensions from the tree size from, which must be on it, and
// returns the size at its end: the store's head. It reads only each record's header.
func FollowExtensions(ctx context.Context, store objectstore.ObjectStore, logID string, from int64) (int64, error) {
	for {
		to, err := readExtensionEnd(ctx, store, logID, from)
		if err != nil {
			return 0, err
		}
		if to < 0 {
			return from, nil
		}
		from = to
	}
}

// readExtensionEnd returns the size the extension of from makes, or −1 when there is none.
func readExtensionEnd(ctx context.Context, store objectstore.ObjectStore, logID string, from int64) (int64, error) {
	output, err := store.GetObjectStream(ctx, ExtensionPath(logID, from), nil)
	if err != nil {
		if te.ErrorCode(err) == te.ENotFound {
			return -1, nil
		}
		return 0, err
	}
	defer output.Body.Close()

	header, err := readExtensionHeader(bufio.NewReader(output.Body))
	if err != nil {
		return 0, err
	}
	if header.origin != Origin(logID) || header.from != from {
		return 0, fmt.Errorf("%w: the record at size %d is from %d of %q", ErrMalformedExtension, from, header.from, header.origin)
	}

	return header.to, nil
}
