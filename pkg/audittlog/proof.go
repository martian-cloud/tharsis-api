package audittlog

import (
	"errors"
	"fmt"

	"golang.org/x/mod/sumdb/tlog"
)

// RangeNode is the root of a perfect subtree: the 2^Level leaves from Index*2^Level.
type RangeNode struct {
	Index int64
	Level int
}

// StoredHashIndex returns the node's index among the tree's stored hashes, which tlog.HashReader reads.
func (n RangeNode) StoredHashIndex() int64 {
	return tlog.StoredHashIndex(n.Level, n.Index)
}

// CompactRange returns the compact range of [begin, end): the fewest perfect subtrees, each aligned to its own
// size, that cover the range, left to right. Their roots summarize the range; a range proof is the compact range
// of each side of the proved range.
func CompactRange(begin, end int64) []RangeNode {
	var nodes []RangeNode
	for begin < end {
		level := 0
		for {
			size := int64(1) << (level + 1)
			if begin%size != 0 || begin+size > end {
				break
			}
			level++
		}
		nodes = append(nodes, RangeNode{Level: level, Index: begin >> level})
		begin += int64(1) << level
	}
	return nodes
}

// ReadCompactRange reads the roots of the compact range of [begin, end) from a tree's stored hashes.
func ReadCompactRange(begin, end int64, reader tlog.HashReader) ([]tlog.Hash, error) {
	nodes := CompactRange(begin, end)
	if len(nodes) == 0 {
		return nil, nil
	}

	indexes := make([]int64, len(nodes))
	for i, node := range nodes {
		indexes[i] = node.StoredHashIndex()
	}

	return reader.ReadHashes(indexes)
}

// RangeRoot rebuilds the root of the tree of size from a range proof: the compact range of [0, start) (left),
// the leaf hashes of [start, end) (leaves, each tlog.RecordHash of an event hash), and the compact range of
// [end, size) (right). A verifier compares the result with the root of a checkpoint of that size; a match proves
// that leaves are exactly the tree's leaves at those positions.
func RangeRoot(start, end, size int64, left, leaves, right []tlog.Hash) (tlog.Hash, error) {
	if start < 0 || start > end || end > size || size == 0 {
		return tlog.Hash{}, fmt.Errorf("invalid range [%d, %d) of a tree of size %d", start, end, size)
	}

	leftNodes := CompactRange(0, start)
	rightNodes := CompactRange(end, size)
	if len(left) != len(leftNodes) {
		return tlog.Hash{}, fmt.Errorf("left compact range has %d hashes, expected %d", len(left), len(leftNodes))
	}
	if int64(len(leaves)) != end-start {
		return tlog.Hash{}, fmt.Errorf("range has %d leaves, expected %d", len(leaves), end-start)
	}
	if len(right) != len(rightNodes) {
		return tlog.Hash{}, fmt.Errorf("right compact range has %d hashes, expected %d", len(right), len(rightNodes))
	}

	// The stack is the compact range of [0, p) as nodes are appended at p; its levels strictly decrease. An
	// appended node is aligned to its own size, so when the top has the same level the two are siblings.
	type node struct {
		hash  tlog.Hash
		level int
	}
	var stack []node
	push := func(level int, hash tlog.Hash) {
		for len(stack) > 0 && stack[len(stack)-1].level == level {
			hash = tlog.NodeHash(stack[len(stack)-1].hash, hash)
			stack = stack[:len(stack)-1]
			level++
		}
		stack = append(stack, node{hash: hash, level: level})
	}

	for i, n := range leftNodes {
		push(n.Level, left[i])
	}
	for _, leaf := range leaves {
		push(0, leaf)
	}
	for i, n := range rightNodes {
		push(n.Level, right[i])
	}

	if len(stack) == 0 {
		return tlog.Hash{}, errors.New("empty tree")
	}

	// The RFC 6962 root of a tree is its compact range folded from the right.
	root := stack[len(stack)-1].hash
	for i := len(stack) - 2; i >= 0; i-- {
		root = tlog.NodeHash(stack[i].hash, root)
	}

	return root, nil
}
