package providerutil

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadSSELine(t *testing.T) {
	t.Run("short line", func(t *testing.T) {
		r := bufio.NewReader(strings.NewReader("data: hi\n"))
		line, err := ReadSSELine(r, 64)
		if err != nil || line != "data: hi\n" {
			t.Fatalf("ReadSSELine = %q, %v", line, err)
		}
	})

	t.Run("multi-buffer line within limit", func(t *testing.T) {
		payload := "data: " + strings.Repeat("a", 100) + "\n"
		r := bufio.NewReaderSize(strings.NewReader(payload), 16)
		line, err := ReadSSELine(r, len(payload))
		if err != nil || line != payload {
			t.Fatalf("ReadSSELine len=%d err=%v, want len=%d nil", len(line), err, len(payload))
		}
	})

	t.Run("eof partial line", func(t *testing.T) {
		r := bufio.NewReader(strings.NewReader("data: partial"))
		line, err := ReadSSELine(r, 64)
		if !errors.Is(err, io.EOF) || line != "data: partial" {
			t.Fatalf("ReadSSELine = %q, %v", line, err)
		}
	})

	t.Run("exceeds max bytes without newline", func(t *testing.T) {
		r := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", 100)), 16)
		_, err := ReadSSELine(r, 32)
		if !errors.Is(err, ErrSSELineTooLong) {
			t.Fatalf("ReadSSELine error = %v, want ErrSSELineTooLong", err)
		}
	})
}
