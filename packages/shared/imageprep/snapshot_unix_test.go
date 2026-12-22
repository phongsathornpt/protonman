//go:build unix

package imageprep

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestSnapshotLocalRejectsFIFOWithoutBlocking(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "image.png")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := SnapshotLocal(fifo)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected SnapshotLocal to reject FIFO")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SnapshotLocal blocked on FIFO")
	}
}
