//go:build unix

package safeio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestReadFileBoundedRejectsFIFOWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := ReadFileBounded(fifo, 64, ReadOptions{RejectSymlink: true, RequireRegular: true})
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected FIFO to be rejected")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadFileBounded blocked on FIFO")
	}
}

func TestReadFileBoundedRejectsSymlinkToFIFOWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(fifo, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := ReadFileBounded(link, 64, ReadOptions{RejectSymlink: false, RequireRegular: true})
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected symlink to FIFO to be rejected")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadFileBounded blocked opening symlink to FIFO")
	}
}

func TestReadFileBoundedRejectsOversizedAndDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadFileBounded(dir, 64, ReadOptions{RejectSymlink: true, RequireRegular: true}); err == nil {
		t.Fatal("expected directory to be rejected")
	}
	large := filepath.Join(dir, "large.txt")
	if err := os.WriteFile(large, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFileBounded(large, 4, ReadOptions{RejectSymlink: true, RequireRegular: true}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized error = %v, want ErrTooLarge", err)
	}
}
