//go:build darwin

package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
)

// Node is one directory in the scanned tree. Size and Files are cumulative,
// including every descendant.
type Node struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Size     int64   `json:"size"`
	Files    int64   `json:"files"`
	Children []*Node `json:"children,omitempty"`
}

// Scanner walks a directory tree concurrently. It never follows symlinks and
// never crosses a filesystem boundary, so a scan of $HOME cannot wander into
// /System or an external volume.
type Scanner struct {
	rootDev  int32
	apparent bool
	sem      chan struct{}

	denied atomic.Int64
	count  *Counter // live progress; includes every link of a hardlinked file

	seenMu sync.Mutex
	seen   map[[2]uint64]struct{} // dev+inode of multiply-linked files
}

// Directory names that are macOS bookkeeping, not user data.
var skipNames = map[string]bool{
	".Spotlight-V100":         true,
	".fseventsd":              true,
	".DocumentRevisions-V100": true,
	".TemporaryItems":         true,
	".Trashes":                true,
	".vol":                    true,
}

var skipPaths = map[string]bool{
	"/dev":            true,
	"/net":            true,
	"/home":           true,
	"/Volumes":        true,
	"/System/Volumes": true,
	"/private/var/vm": true, // swapfiles: huge, meaningless, unreadable
}

// sfDataless marks a cloud placeholder (iCloud, OneDrive, Dropbox, …). Listing
// such a directory makes macOS fetch it from the network: the scan would stall,
// or hang offline, to measure something that occupies no local space.
const sfDataless = 0x40000000 // SF_DATALESS in <sys/stat.h>

// DefaultParallelism is deliberately far above the core count: a walker spends
// nearly all its time blocked in readdir/lstat, where it holds no CPU. Sizing
// the pool to NumCPU leaves the disk queue starved.
func DefaultParallelism() int {
	if n := runtime.NumCPU() * 8; n > 32 {
		return n
	}
	return 32
}

func NewScanner(root string, apparent bool, par int) (*Scanner, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(root, &st); err != nil {
		return nil, err
	}
	if par < 1 {
		par = DefaultParallelism()
	}
	return &Scanner{
		rootDev:  st.Dev,
		apparent: apparent,
		sem:      make(chan struct{}, par),
		seen:     make(map[[2]uint64]struct{}),
		count:    &Counter{},
	}, nil
}

// readDirUnsorted skips the lexical sort os.ReadDir performs; nothing here
// depends on entry order, and the sort is pure overhead across millions of
// entries.
func readDirUnsorted(path string) ([]os.DirEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// Denied reports how many directories were unreadable (permissions, FUSE, …).
func (s *Scanner) Denied() int64 { return s.denied.Load() }

func (s *Scanner) Scan(root string) *Node {
	n := &Node{Name: filepath.Base(root), Path: root}
	s.walk(n)
	return n
}

func (s *Scanner) walk(n *Node) {
	ents, err := readDirUnsorted(n.Path)
	if err != nil {
		s.denied.Add(1)
		return
	}

	var wg sync.WaitGroup
	for _, e := range ents {
		name := e.Name()
		full := filepath.Join(n.Path, name)
		if skipNames[name] || skipPaths[full] {
			continue
		}
		// d_type is free; Info() costs an lstat. Reject symlinks before paying.
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}

		info, err := e.Info()
		if err != nil {
			s.denied.Add(1)
			continue
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Dev != s.rootDev {
			continue
		}

		if e.IsDir() {
			if st.Flags&sfDataless != 0 {
				continue
			}
			child := &Node{Name: name, Path: full}
			n.Children = append(n.Children, child)
			select {
			case s.sem <- struct{}{}:
				wg.Add(1)
				go func(c *Node) {
					defer wg.Done()
					defer func() { <-s.sem }()
					s.walk(c)
				}(child)
			default:
				s.walk(child) // pool exhausted: recurse inline rather than queue
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		s.count.files.Add(1)
		// A hardlinked file occupies its blocks once, not once per link.
		if st.Nlink > 1 && !s.claim(st) {
			continue
		}

		size := st.Blocks * 512
		if s.apparent {
			size = st.Size
		}
		n.Size += size
		s.count.bytes.Add(size)
		n.Files++
	}
	wg.Wait()

	// Children are complete now; fold them in. Only this goroutine touches n.
	for _, c := range n.Children {
		n.Size += c.Size
		n.Files += c.Files
	}
}

func (s *Scanner) claim(st *syscall.Stat_t) bool {
	k := [2]uint64{uint64(uint32(st.Dev)), st.Ino}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if _, dup := s.seen[k]; dup {
		return false
	}
	s.seen[k] = struct{}{}
	return true
}

// Prune sorts each level by size descending and keeps the top n entries, to
// maxDepth levels below the root.
func Prune(n *Node, maxDepth, top int) {
	if maxDepth <= 0 {
		n.Children = nil
		return
	}
	sort.Slice(n.Children, func(i, j int) bool { return n.Children[i].Size > n.Children[j].Size })
	if len(n.Children) > top {
		n.Children = n.Children[:top]
	}
	for _, c := range n.Children {
		Prune(c, maxDepth-1, top)
	}
}

// Usage is the fill state of the volume backing a path.
type Usage struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
	Used  int64 `json:"used"`
}

func VolumeUsage(path string) (Usage, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return Usage{}, err
	}
	bs := int64(fs.Bsize)
	total := int64(fs.Blocks) * bs
	free := int64(fs.Bavail) * bs
	return Usage{Total: total, Free: free, Used: total - free}, nil
}

// Measure sizes one directory with the same rules as a full scan. files counts
// every regular file, hardlinks included: it is the number of unlinks needed to
// empty the directory.
//
// An unreadable root is an error, not a size of zero: macOS privacy protection
// (TCC) blocks ~/.Trash unless the terminal has Full Disk Access, and "empty"
// would be a lie.
func Measure(path string, c *Counter) (size, files int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	_, err = f.Readdirnames(1)
	f.Close()
	if err != nil && err != io.EOF {
		return 0, 0, err
	}
	s, err := NewScanner(path, false, 0)
	if err != nil {
		return 0, 0, err
	}
	s.count = c
	before := c.files.Load()
	size = s.Scan(path).Size
	return size, c.files.Load() - before, nil
}
