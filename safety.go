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

// DeleteContents removes everything inside dir, leaving dir itself in place, and
// reports each file to c as it goes. It carries on past failures: failed is how
// many entries remain because of one, err is the first.
//
// dir must already have passed ValidatePath. Device identity is re-checked at
// every level, so a mount point anywhere below dir is left alone. Symlinks are
// unlinked, not followed.
//
// freed counts a file only when its last link goes: unlinking one name of a
// hardlinked file (pnpm, uv) gives nothing back to the disk.
func DeleteContents(dir string, c *Counter) (freed int64, failed int, err error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(dir, &st); err != nil {
		return 0, 1, err
	}
	d := &deleter{dev: st.Dev, count: c}
	d.empty(dir, &st)
	return d.freed, d.failed, d.err
}

type deleter struct {
	dev    int32
	count  *Counter
	freed  int64
	failed int
	err    error
}

func (d *deleter) fail(err error) {
	d.failed++
	if d.err == nil {
		d.err = err
	}
}

// empty deletes the contents of dir, which want describes, and reports whether
// nothing was left behind.
func (d *deleter) empty(dir string, want *syscall.Stat_t) bool {
	names, err := readNamesNoFollow(dir, want)
	if err != nil {
		d.fail(err)
		return false
	}
	clear := true
	for _, name := range names {
		child := filepath.Join(dir, name)

		var st syscall.Stat_t
		if err := syscall.Lstat(child, &st); err != nil {
			if err != syscall.ENOENT {
				d.fail(&os.PathError{Op: "lstat", Path: child, Err: err})
				clear = false
			}
			continue
		}
		if st.Dev != d.dev {
			clear = false // mount point: not ours to delete
			continue
		}
		mode := st.Mode & syscall.S_IFMT
		if mode == syscall.S_IFDIR && !d.empty(child, &st) {
			clear = false // already accounted for; rmdir would only fail again
			continue
		}
		if err := os.Remove(child); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				d.fail(err)
				clear = false
			}
			continue
		}
		if mode == syscall.S_IFDIR {
			continue
		}
		if st.Nlink <= 1 {
			d.freed += st.Blocks * 512
			d.count.bytes.Add(st.Blocks * 512)
		}
		if mode == syscall.S_IFREG {
			d.count.files.Add(1)
		}
	}
	return clear
}

// readNamesNoFollow lists dir only if it is still the directory we lstat'ed: if
// it was swapped for a symlink in between, the open fails or the inode differs.
func readNamesNoFollow(dir string, want *syscall.Stat_t) ([]string, error) {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var got syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &got); err != nil {
		return nil, err
	}
	if got.Dev != want.Dev || got.Ino != want.Ino {
		return nil, refuse("err.changed", dir)
	}
	return f.Readdirnames(-1)
}
