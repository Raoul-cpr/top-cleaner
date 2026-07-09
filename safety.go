//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrRefused means a path failed a guardrail. It is never a transient error:
// retrying, or running with more privilege, is the wrong response.
var ErrRefused = errors.New("refused")

// refusedError localises its text while staying matchable with errors.Is,
// which compares identity rather than message.
type refusedError struct{ detail string }

func (e *refusedError) Error() string        { return t("refused") + ": " + e.detail }
func (e *refusedError) Is(target error) bool { return target == ErrRefused }
func refuse(key string, a ...any) error      { return &refusedError{fmt.Sprintf(t(key), a...)} }

// Directories under $HOME that hold irreplaceable data. Matched against the
// path *after* symlink resolution, so a symlink cannot smuggle a path past.
var protectedPrefixes = []string{
	"Documents",
	"Desktop",
	"Downloads",
	"Pictures",
	"Movies",
	"Music",
	"Public",
	"Applications",
	".ssh",
	".gnupg",
	".aws",
	".config",
	".password-store",
	"Library/Mobile Documents", // iCloud Drive
	"Library/Keychains",
	"Library/Application Support",
	"Library/Preferences",
	"Library/Messages",
	"Library/Mail",
	"Library/Photos",
}

// Matched exactly: you may clean inside these, never the directory itself.
var protectedExact = []string{
	"Library",
	"Library/Caches",
	"Library/Developer",
	"Library/Developer/Xcode",
	".cache",
	".cargo",
	".npm",
	"go",
	"go/pkg",
}

// HomeDir returns $HOME with every symlink resolved, so comparisons against it
// are comparisons of real paths.
func HomeDir() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(h)
}

// ValidatePath decides whether p may have its contents deleted, and returns the
// resolved real path if so.
//
// Every check is a veto; there is no override flag, because the whole point of
// the guardrail is that a tired operator at 2am cannot argue with it.
func ValidatePath(p string) (string, error) {
	if os.Geteuid() == 0 {
		return "", refuse("err.root")
	}
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		return "", refuse("err.not_abs", p)
	}

	// The path itself must be a real directory, not a symlink: deleting the
	// contents of a symlink means deleting the contents of its target.
	li, err := os.Lstat(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	if li.Mode()&os.ModeSymlink != 0 {
		return "", refuse("err.symlink", p)
	}
	if !li.IsDir() {
		return "", refuse("err.not_dir", p)
	}

	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(home, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", refuse("err.outside", real, home)
	}
	for _, e := range protectedExact {
		if rel == e {
			return "", refuse("err.protected", real)
		}
	}
	for _, pre := range protectedPrefixes {
		if rel == pre || strings.HasPrefix(rel, pre+string(filepath.Separator)) {
			return "", refuse("err.protected", real)
		}
	}

	// A different device below $HOME means a mounted volume (disk image, network
	// share). Never delete across a mount we did not expect.
	if err := sameDevice(home, real); err != nil {
		return "", err
	}
	return real, nil
}

func sameDevice(a, b string) error {
	var sa, sb syscall.Stat_t
	if err := syscall.Lstat(a, &sa); err != nil {
		return err
	}
	if err := syscall.Lstat(b, &sb); err != nil {
		return err
	}
	if sa.Dev != sb.Dev {
		return refuse("err.volume", b)
	}
	return nil
}

// DeleteContents removes everything inside dir, leaving dir itself in place.
//
// dir must already have passed ValidatePath. Children are re-checked for
// device identity: a mount point appearing inside a cache directory is skipped
// rather than descended into. Symlinked children are unlinked, not followed.
func DeleteContents(dir string) (freed int64, err error) {
	var dst syscall.Stat_t
	if err := syscall.Lstat(dir, &dst); err != nil {
		return 0, err
	}

	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var firstErr error
	for _, e := range ents {
		child := filepath.Join(dir, e.Name())

		var cst syscall.Stat_t
		if err := syscall.Lstat(child, &cst); err != nil {
			continue
		}
		if cst.Dev != dst.Dev {
			continue // mount point: not ours to delete
		}

		var size int64
		if e.IsDir() {
			size, _ = DirSize(child)
		} else {
			size = cst.Blocks * 512
		}

		// os.RemoveAll unlinks a symlink rather than following it.
		if err := os.RemoveAll(child); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		freed += size
	}
	return freed, firstErr
}
