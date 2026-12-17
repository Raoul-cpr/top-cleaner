//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHome points $HOME at a scratch dir so guardrails can be exercised
// without touching the real one.
func fakeHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	home, err := HomeDir()
	if err != nil {
		t.Fatalf("HomeDir: %v", err)
	}
	return home
}

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	return p
}

func TestValidatePathAcceptsCacheDir(t *testing.T) {
	home := fakeHome(t)
	cache := mkdir(t, home, "Library", "Caches", "pip")

	got, err := ValidatePath(cache)
	if err != nil {
		t.Fatalf("expected %s to be cleanable, got %v", cache, err)
	}
	if got != cache {
		t.Fatalf("resolved path = %q, want %q", got, cache)
	}
}

func TestValidatePathRefuses(t *testing.T) {
	home := fakeHome(t)

	mkdir(t, home, "Documents", "taxes")
	mkdir(t, home, "Library", "Caches")
	mkdir(t, home, ".ssh")
	outside := mkdir(t, t.TempDir(), "elsewhere")

	file := filepath.Join(home, "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		path string
	}{
		{"home itself", home},
		{"parent of home", filepath.Dir(home)},
		{"outside home", outside},
		{"Documents", filepath.Join(home, "Documents")},
		{"inside Documents", filepath.Join(home, "Documents", "taxes")},
		{"ssh keys", filepath.Join(home, ".ssh")},
		{"Library itself", filepath.Join(home, "Library")},
		{"Caches itself", filepath.Join(home, "Library", "Caches")},
		{"a regular file", file},
		{"relative path", "Library/Caches"},
		{"traversal", filepath.Join(home, "Library", "Caches", "..", "..", "Documents")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidatePath(tc.path); err == nil {
				t.Fatalf("ValidatePath(%q) = nil, want refusal", tc.path)
			}
		})
	}
}

// A symlink must never be treated as the directory it points at: cleaning the
// link's "contents" would clean the target's.
func TestValidatePathRefusesSymlinks(t *testing.T) {
	home := fakeHome(t)
	mkdir(t, home, "Documents")
	mkdir(t, home, "Library", "Caches")
	outside := mkdir(t, t.TempDir(), "victim")

	toDocs := filepath.Join(home, "Library", "Caches", "docs-link")
	if err := os.Symlink(filepath.Join(home, "Documents"), toDocs); err != nil {
		t.Fatal(err)
	}
	toOutside := filepath.Join(home, "Library", "Caches", "escape")
	if err := os.Symlink(outside, toOutside); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{toDocs, toOutside} {
		if _, err := ValidatePath(p); !errors.Is(err, ErrRefused) {
			t.Fatalf("ValidatePath(%q) = %v, want ErrRefused", p, err)
		}
	}
}

// DeleteContents empties a directory but leaves it standing, and unlinks
// symlinks instead of following them into whatever they point at.
func TestDeleteContentsDoesNotFollowSymlinks(t *testing.T) {
	home := fakeHome(t)
	cache := mkdir(t, home, "Library", "Caches", "pip")

	canaryDir := mkdir(t, home, "Documents")
	canary := filepath.Join(canaryDir, "important.txt")
	if err := os.WriteFile(canary, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(cache, "blob"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	mkdir(t, cache, "sub", "deep")
	if err := os.Symlink(canaryDir, filepath.Join(cache, "link-to-docs")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := DeleteContents(cache, &Counter{}); err != nil {
		t.Fatalf("DeleteContents: %v", err)
	}

	ents, err := os.ReadDir(cache)
	if err != nil {
		t.Fatalf("cache dir should still exist: %v", err)
	}
	if len(ents) != 0 {
		t.Fatalf("cache not emptied, %d entries remain", len(ents))
	}
	if _, err := os.Stat(canary); err != nil {
		t.Fatalf("canary destroyed through symlink: %v", err)
	}
}

// Every hardcoded target must sit somewhere the guardrails would allow. This
// catches a registry entry that names a protected path.
func TestRegistryTargetsAreCleanablePaths(t *testing.T) {
	home := fakeHome(t)
	for _, tgt := range registry(home) {
		if err := os.MkdirAll(tgt.Path, 0o755); err != nil {
			t.Fatalf("%s: %v", tgt.ID, err)
		}
		if _, err := ValidatePath(tgt.Path); err != nil {
			t.Errorf("target %q (%s) is not cleanable: %v", tgt.ID, tgt.Path, err)
		}
	}
}

func TestCheckIDsRejectsTypos(t *testing.T) {
	home := fakeHome(t)
	targets := registry(home)

	if err := checkIDs(map[string]bool{"npm": true, "pip": true}, targets); err != nil {
		t.Fatalf("known ids rejected: %v", err)
	}
	if err := checkIDs(map[string]bool{}, targets); err != nil {
		t.Fatalf("empty filter rejected: %v", err)
	}
	err := checkIDs(map[string]bool{"npmm": true}, targets)
	if err == nil {
		t.Fatal("checkIDs accepted a typo, --only would silently no-op")
	}
	if !strings.Contains(err.Error(), "npmm") {
		t.Errorf("error should name the bad id, got: %v", err)
	}
}

func TestHumanize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{999, "999 B"},
		{1000, "1.0 kB"},
		{1500, "1.5 kB"},
		{150_000, "150 kB"},
		{82_000_000_000, "82.0 GB"},
		{460_000_000_000, "460 GB"},
	}
	for _, tc := range cases {
		if got := humanize(tc.in); got != tc.want {
			t.Errorf("humanize(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParsePS(t *testing.T) {
	pid, rss, comm, ok := parsePS("  1234  56789 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper")
	if !ok {
		t.Fatal("parsePS failed on a line with spaces in comm")
	}
	if pid != 1234 || rss != 56789 {
		t.Errorf("pid=%d rss=%d, want 1234/56789", pid, rss)
	}
	if filepath.Base(comm) != "Google Chrome Helper" {
		t.Errorf("comm base = %q", filepath.Base(comm))
	}
	if _, _, _, ok := parsePS("garbage"); ok {
		t.Error("parsePS accepted garbage")
	}
}
