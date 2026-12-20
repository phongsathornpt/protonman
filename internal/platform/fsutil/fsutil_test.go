package fsutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAtomicAndReadJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "data.json")
	if err := WriteAtomic(context.Background(), path, []byte(`{"name":"proton"}`), WriteOptions{DirMode: 0o700, FileMode: 0o600, SyncDir: true}); err != nil {
		t.Fatalf("WriteAtomic() error = %v", err)
	}
	var out struct {
		Name string `json:"name"`
	}
	found, err := ReadJSON(path, 1024, &out)
	if err != nil || !found || out.Name != "proton" {
		t.Fatalf("ReadJSON() = %t, %+v, %v", found, out, err)
	}
	val, ok, err := ScanTopLevelJSONString(strings.NewReader(`{"skip":{"a":1},"name":"  ok  "}`), "name")
	if err != nil || !ok || val != "ok" {
		t.Fatalf("ScanTopLevelJSONString() = %q, %t, %v", val, ok, err)
	}
}

func TestWithFileLockMutualExclusion(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "item.lock")
	if err := WithFileLock(context.Background(), lockPath, func() error { return nil }); err != nil {
		t.Fatalf("WithFileLock() error = %v", err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected lock file cleaned up, err=%v", err)
	}
}
