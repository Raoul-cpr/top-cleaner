//go:build darwin

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// cCommand runs a helper with a neutral locale.
//
// This is not cosmetic. `sysctl -n vm.swapusage` prints "33641,94M" under a
// French locale; ParseFloat rejects the comma and the swap figure silently
// reads as zero — a bug visible only to the users the translation exists for.
func cCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LC_NUMERIC=C", "LANG=C")
	return cmd
}

// MemStats mirrors the breakdown Activity Monitor shows.
type MemStats struct {
	Total      int64 `json:"total"`
	App        int64 `json:"app"`
	Wired      int64 `json:"wired"`
	Compressed int64 `json:"compressed"`
	Cached     int64 `json:"cached"`
	Free       int64 `json:"free"`
	SwapUsed   int64 `json:"swap_used"`
}

func (m MemStats) Used() int64 { return m.App + m.Wired + m.Compressed }

// Proc is one program, with every process sharing its name folded together.
type Proc struct {
	Name  string `json:"name"`
	RSS   int64  `json:"rss"`
	Count int    `json:"count"`
	PID   int    `json:"pid"` // the largest single process
}

func ReadMemStats() (MemStats, error) {
	var m MemStats

	total, err := sysctlInt("hw.memsize")
	if err != nil {
		return m, fmt.Errorf("hw.memsize: %w", err)
	}
	m.Total = total

	out, err := cCommand("/usr/bin/vm_stat").Output()
	if err != nil {
		return m, fmt.Errorf("vm_stat: %w", err)
	}

	pageSize := int64(4096)
	pages := map[string]int64{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "Mach Virtual Memory Statistics") {
			if i := strings.Index(line, "page size of "); i >= 0 {
				fmt.Sscanf(line[i:], "page size of %d bytes", &pageSize)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "."))
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		pages[strings.TrimSpace(k)] = n
	}

	p := func(k string) int64 { return pages[k] * pageSize }

	// "App memory" is anonymous pages minus what the kernel may reclaim freely.
	m.App = p("Anonymous pages") - p("Pages purgeable")
	if m.App < 0 {
		m.App = 0
	}
	m.Wired = p("Pages wired down")
	m.Compressed = p("Pages occupied by compressor")
	m.Cached = p("File-backed pages")
	m.Free = p("Pages free") + p("Pages speculative")
	m.SwapUsed = readSwapUsed()

	return m, nil
}

// sysctlInt reads an integer sysctl. The stdlib syscall package exposes only a
// 32-bit accessor on darwin, and hw.memsize overflows it.
func sysctlInt(name string) (int64, error) {
	out, err := cCommand("/usr/sbin/sysctl", "-n", name).Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
}

// readSwapUsed parses `sysctl -n vm.swapusage`; a missing value is not fatal.
// Output looks like: total = 3072.00M  used = 1234.50M  free = 1837.50M
func readSwapUsed() int64 {
	out, err := cCommand("/usr/sbin/sysctl", "-n", "vm.swapusage").Output()
	if err != nil {
		return 0
	}
	_, after, ok := strings.Cut(string(out), "used = ")
	if !ok {
		return 0
	}
	tok := strings.Fields(after)
	if len(tok) == 0 {
		return 0
	}
	return parseSizeSuffix(tok[0])
}

func parseSizeSuffix(s string) int64 {
	if s == "" {
		return 0
	}
	mult, ok := map[byte]float64{'K': 1 << 10, 'M': 1 << 20, 'G': 1 << 30, 'T': 1 << 40}[s[len(s)-1]]
	if !ok {
		return 0
	}
	v, err := strconv.ParseFloat(s[:len(s)-1], 64)
	if err != nil {
		return 0
	}
	return int64(v * mult)
}

// TopProcs lists the heaviest programs by resident set size.
//
// RSS counts shared pages (frameworks, the dyld cache) against every process
// that maps them, so these numbers sum to more than the machine's RAM. They
// rank reliably; they do not add up.
func TopProcs(limit int) ([]Proc, error) {
	out, err := cCommand("/bin/ps", "-axo", "pid=,rss=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}

	agg := map[string]*Proc{}
	peak := map[string]int64{} // largest single process behind each name
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		pid, rssKB, comm, ok := parsePS(sc.Text())
		if !ok || rssKB == 0 {
			continue
		}
		name := filepath.Base(comm)
		rss := rssKB * 1024

		p := agg[name]
		if p == nil {
			p = &Proc{Name: name}
			agg[name] = p
		}
		p.Count++
		p.RSS += rss
		if rss > peak[name] {
			peak[name] = rss
			p.PID = pid
		}
	}

	procs := make([]Proc, 0, len(agg))
	for _, p := range agg {
		procs = append(procs, *p)
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].RSS > procs[j].RSS })
	if len(procs) > limit {
		procs = procs[:limit]
	}
	return procs, nil
}

// parsePS splits "  123  45678 /path/to/Some App Helper" — comm may hold spaces.
func parsePS(line string) (pid int, rssKB int64, comm string, ok bool) {
	line = strings.TrimSpace(line)
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return
	}
	pid, err := strconv.Atoi(line[:i])
	if err != nil {
		return
	}
	rest := strings.TrimLeft(line[i:], " \t")
	j := strings.IndexAny(rest, " \t")
	if j < 0 {
		return
	}
	rssKB, err = strconv.ParseInt(rest[:j], 10, 64)
	if err != nil {
		return
	}
	comm = strings.TrimSpace(rest[j:])
	if comm == "" {
		return
	}
	return pid, rssKB, comm, true
}
