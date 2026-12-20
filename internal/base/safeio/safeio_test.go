package safeio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAllBounded(t *testing.T) {
	got, err := ReadAllBounded(strings.NewReader("1234"), 4)
	if err != nil || string(got) != "1234" {
		t.Fatalf("ReadAllBounded = %q, %v", got, err)
	}
	if _, err := ReadAllBounded(strings.NewReader("12345"), 4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized error = %v, want ErrTooLarge", err)
	}
}

func TestReadFileBoundedRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := ReadFileBounded(link, 64, ReadOptions{RejectSymlink: true, RequireRegular: true}); err == nil {
		t.Fatal("expected symlink to be rejected")
	}
	got, err := ReadFileBounded(target, 64, ReadOptions{RejectSymlink: true, RequireRegular: true})
	if err != nil || string(got) != "ok" {
		t.Fatalf("regular read = %q, %v", got, err)
	}
}
