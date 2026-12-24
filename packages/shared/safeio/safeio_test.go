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
	otherDir := t.TempDir()
	crossLink := filepath.Join(otherDir, "cross.txt")
	if err := os.Symlink(target, crossLink); err == nil {
		got, err = ReadFileBounded(crossLink, 64, ReadOptions{RejectSymlink: false, RequireRegular: true})
		if err != nil || string(got) != "ok" {
			t.Fatalf("cross-dir symlink read with RejectSymlink=false = %q, %v", got, err)
		}
	}
	if _, err := ReadFileBounded("", 64, ReadOptions{RejectSymlink: true, RequireRegular: true}); err == nil {
		t.Fatal("expected empty path to be rejected")
	}
	if _, err := ReadFileBounded(target+"\x00x", 64, ReadOptions{RejectSymlink: true, RequireRegular: true}); err == nil {
		t.Fatal("expected NUL path to be rejected")
	}
}

func TestOpenParentRootAndStatAndOpenFile(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, name, err := OpenParentRoot(filePath)
	if err != nil {
		t.Fatalf("OpenParentRoot: %v", err)
	}
	_ = root.Close()
	if name != "sample.txt" {
		t.Fatalf("name = %q, want sample.txt", name)
	}
	if _, _, err := OpenParentRoot("/"); err == nil {
		t.Fatal("expected root directory path to be rejected")
	}
	info, err := Stat(filePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 5 {
		t.Fatalf("Stat = (%v, %v), want regular file size 5", info, err)
	}
	f, finfo, err := OpenFile(filePath, ReadOptions{RejectSymlink: true, RequireRegular: true})
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	_ = f.Close()
	if finfo.Size() != 5 {
		t.Fatalf("OpenFile size = %d, want 5", finfo.Size())
	}
}
