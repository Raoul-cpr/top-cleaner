//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, size int, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The bar is deleted/measured: if the two counts disagree it stops short of
// 100%, or overshoots. Hardlinks and symlinks are where they could diverge.
func TestDeletionCountMatchesMeasure(t *testing.T) {
	home := fakeHome(t)
	cache := mkdir(t, home, "Library", "Caches", "pip")
	deep := mkdir(t, cache, "a", "b")
	one := writeFile(t, 4096, cache, "one")
	writeFile(t, 4096, deep, "two")
	if err := os.Link(one, filepath.Join(deep, "one-again")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(one, filepath.Join(deep, "link")); err != nil {
		t.Fatal(err)
	}

	size, files, err := Measure(cache, &Counter{})
	if err != nil {
		t.Fatal(err)
	}
	var c Counter
	freed, failed, err := DeleteContents(cache, &c)
	if err != nil || failed != 0 {
		t.Fatalf("DeleteContents: failed=%d err=%v", failed, err)
	}
	if files != 3 || c.files.Load() != files {
		t.Errorf("measured %d files, deleted %d, want 3 and 3", files, c.files.Load())
	}
	if freed != size {
		t.Errorf("freed %d, measured %d", freed, size)
	}
}

// A file still linked from outside the cache gives no space back.
func TestFreedIgnoresFilesLinkedElsewhere(t *testing.T) {
	home := fakeHome(t)
	cache := mkdir(t, home, "Library", "Caches", "pip")
	f := writeFile(t, 4096, cache, "shared")
	if err := os.Link(f, filepath.Join(home, "kept")); err != nil {
		t.Fatal(err)
	}
	freed, _, err := DeleteContents(cache, &Counter{})
	if err != nil {
		t.Fatal(err)
	}
	if freed != 0 {
		t.Errorf("freed = %d, want 0", freed)
	}
}

// Regression: a ~/.Trash blocked by macOS read as empty, hence "Nothing to clean".
func TestMeasureReportsUnreadableRoot(t *testing.T) {
	dir := mkdir(t, t.TempDir(), "trash")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if _, _, err := Measure(dir, &Counter{}); !errors.Is(err, os.ErrPermission) {
		t.Errorf("err = %v, want a permission error", err)
	}
}

// One undeletable directory must not stop the rest, and is counted once.
func TestDeleteContentsContinuesPastFailures(t *testing.T) {
	home := fakeHome(t)
	cache := mkdir(t, home, "Library", "Caches", "pip")
	locked := mkdir(t, cache, "x", "locked")
	stuck := writeFile(t, 1, locked, "stuck")
	gone := writeFile(t, 1, cache, "z")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)

	_, failed, err := DeleteContents(cache, &Counter{})
	if err == nil || failed != 1 {
		t.Errorf("failed=%d err=%v, want exactly 1 failure", failed, err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Error("deletion stopped at the first failure")
	}
	if _, err := os.Stat(stuck); err != nil {
		t.Errorf("stuck file should remain: %v", err)
	}
}

func TestFractionAndTruncate(t *testing.T) {
	for _, tc := range []struct {
		done, total int64
		want        float64
	}{{0, 10, 0}, {5, 10, 0.5}, {12, 10, 1}, {0, 0, 1}} {
		if got := fraction(tc.done, tc.total); got != tc.want {
			t.Errorf("fraction(%d, %d) = %v, want %v", tc.done, tc.total, got, tc.want)
		}
	}
	if got := truncate("éèàç", 3); got != "éè…" {
		t.Errorf("truncate = %q", got)
	}
	if got := truncate("abc", 0); got != "" {
		t.Errorf("truncate to 0 = %q", got)
	}
}
