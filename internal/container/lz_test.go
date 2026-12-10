package container

import (
	"bytes"
	"testing"
)

func TestDecompressLongDistanceFlag(t *testing.T) {
	// The high offset bit adds 16 KiB to the base distance of 16 KiB.
	prefix := make([]byte, 32768)
	copy(prefix, "0123456789abcdefghijkl")
	for _, tc := range []struct {
		op   []byte
		size int
	}{
		{[]byte{0x1a, 0, 0}, 4},
		{[]byte{0x18, 10, 0, 0}, 19},
	} {
		stream := append(putLiteralLength(nil, len(prefix)), prefix...)
		stream = append(stream, tc.op...)
		stream = append(stream, 0x11, 0, 0)
		result, err := Decompress(stream, len(prefix)+tc.size)
		if err != nil || !bytes.Equal(result[len(prefix):], prefix[:tc.size]) {
			t.Fatalf("opcode %x: failed to copy %d bytes at distance 32768: %v", tc.op, tc.size, err)
		}
	}
}
