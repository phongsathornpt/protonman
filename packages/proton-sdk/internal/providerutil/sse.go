package providerutil

import (
	"bufio"
	"errors"
	"fmt"
)

// MaxSSELineBytes bounds a single SSE line to prevent unbounded memory growth
// when a peer omits trailing newlines.
const MaxSSELineBytes = 10 << 20 // 10 MiB

// ErrSSELineTooLong indicates an SSE line exceeded its configured maximum size.
var ErrSSELineTooLong = errors.New("SSE line exceeds maximum allowed size")

// ReadSSELine reads a single '\n'-delimited line from r up to maxBytes bytes.
// When io.EOF is reached with a partial line under maxBytes, both the partial
// line and io.EOF are returned.
func ReadSSELine(r *bufio.Reader, maxBytes int) (string, error) {
	if maxBytes <= 0 {
		maxBytes = MaxSSELineBytes
	}
	var buf []byte
	for {
		fragment, err := r.ReadSlice('\n')
		if len(buf)+len(fragment) > maxBytes {
			return "", fmt.Errorf("%w (%d bytes)", ErrSSELineTooLong, maxBytes)
		}
		if len(buf) == 0 && !errors.Is(err, bufio.ErrBufferFull) {
			return string(fragment), err
		}
		buf = append(buf, fragment...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return string(buf), err
		}
	}
}
