package fsutil

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
			t.Fatalf("expected lock file cleaned up, err=%v", err)
		}
	}

	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- WithFileLock(context.Background(), lockPath, func() error {
				cur := active.Add(1)
				for {
					prev := maxActive.Load()
					if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
				active.Add(-1)
				return nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent WithFileLock() error = %v", err)
		}
	}
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent lock holders = %d, want 1", got)
	}
}
