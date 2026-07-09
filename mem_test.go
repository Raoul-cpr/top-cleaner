//go:build darwin

package main

import (
	"strings"
	"testing"
)

// Regression: under a French locale `sysctl` prints "33641,94M" and the swap
// figure silently read as zero. Every helper whose output we parse must run in
// the C locale, whatever the user's environment says.
func TestSubprocessesIgnoreUserLocale(t *testing.T) {
	t.Setenv("LC_ALL", "fr_FR.UTF-8")
	t.Setenv("LC_NUMERIC", "fr_FR.UTF-8")
	t.Setenv("LANG", "fr_FR.UTF-8")

	out, err := cCommand("/usr/sbin/sysctl", "-n", "vm.swapusage").Output()
	if err != nil {
		t.Skipf("sysctl unavailable: %v", err)
	}
	got := string(out)
	if strings.Contains(got, ",") {
		t.Errorf("sysctl leaked the user locale: %q", strings.TrimSpace(got))
	}
	if !strings.Contains(got, ".") {
		t.Errorf("expected a decimal point in %q", strings.TrimSpace(got))
	}
}

// The same locale, through the function that actually consumes the value.
func TestReadSwapUsedUnderFrenchLocale(t *testing.T) {
	t.Setenv("LC_ALL", "fr_FR.UTF-8")

	m, err := ReadMemStats()
	if err != nil {
		t.Skipf("mem stats unavailable: %v", err)
	}
	if m.Total <= 0 {
		t.Fatalf("total memory = %d, want > 0", m.Total)
	}
	// A machine may genuinely use no swap, so we cannot assert > 0 here. What we
	// can assert is that the whole breakdown survived the locale.
	if m.Wired <= 0 || m.Compressed < 0 || m.Used() <= 0 {
		t.Errorf("breakdown broke under fr locale: %+v", m)
	}
}

func TestParseSizeSuffix(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0.00M", 0},
		{"1.00K", 1024},
		{"1.50M", 1572864},
		{"2.00G", 2147483648},
		{"33641.94M", 35276130877},
		{"", 0},
		{"123", 0},   // no unit suffix
		{"1,50M", 0}, // a comma must fail loudly, not silently mis-parse
		{"abcM", 0},
	}
	for _, tc := range cases {
		if got := parseSizeSuffix(tc.in); got != tc.want {
			t.Errorf("parseSizeSuffix(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestTopProcsAggregatesByName(t *testing.T) {
	procs, err := TopProcs(5)
	if err != nil {
		t.Fatalf("TopProcs: %v", err)
	}
	if len(procs) == 0 {
		t.Fatal("no processes returned")
	}
	seen := map[string]bool{}
	for _, p := range procs {
		if seen[p.Name] {
			t.Errorf("name %q appears twice: aggregation failed", p.Name)
		}
		seen[p.Name] = true
		if p.RSS <= 0 || p.Count < 1 || p.PID <= 0 {
			t.Errorf("implausible proc: %+v", p)
		}
	}
	for i := 1; i < len(procs); i++ {
		if procs[i-1].RSS < procs[i].RSS {
			t.Errorf("not sorted by RSS descending at %d", i)
		}
	}
}
