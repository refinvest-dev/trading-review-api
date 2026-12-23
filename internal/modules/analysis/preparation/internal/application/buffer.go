package application

import "errors"

// errTooLarge stops the input builder while it writes, so an oversized file is never stored or cut short.
var errTooLarge = errors.New("analysis input file exceeds the limit")

// boundedBuffer holds the plaintext of one file up to its limit.
type boundedBuffer struct {
	limit int64
	data  []byte
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	size := int64(len(b.data)) + int64(len(p))
	if size > b.limit {
		return 0, errTooLarge
	}
	if size > int64(cap(b.data)) {
		// Grown by hand, so no copy of the plaintext is left behind uncleared.
		grown := make([]byte, len(b.data), min(max(2*int64(cap(b.data)), size), b.limit))
		copy(grown, b.data)
		clear(b.data)
		b.data = grown
	}
	b.data = append(b.data, p...)

	return len(p), nil
}

func (b *boundedBuffer) clear() {
	clear(b.data)
	b.data = nil
}
