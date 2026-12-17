//go:build darwin

package main

import (
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Counter is how a worker tells the display what it has done so far. Workers
// only ever add to it; the display only ever reads it.
type Counter struct {
	files atomic.Int64
	bytes atomic.Int64
}

const progressInterval = 100 * time.Millisecond

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

// startProgress redraws one status line on stderr until the returned function
// is called, which erases it. The spinner and the elapsed time keep moving even
// while a single slow directory blocks the worker.
//
// It draws nothing when stderr is not a real terminal, so pipes, logs and
// --json output stay clean.
func startProgress(line func() string) (stop func()) {
	if os.Getenv("TERM") == "dumb" || termWidth(os.Stderr) == 0 {
		return func() {}
	}
	start := time.Now()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(progressInterval)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-quit:
				os.Stderr.WriteString("\r\x1b[K")
				return
			case <-tick.C:
				s := "  " + string(spinner[i%len(spinner)]) + " " + line() +
					" · " + time.Since(start).Round(time.Second).String()
				// A wrapped line cannot be erased with \r: cut it to the width,
				// read each time because the window may be resized.
				os.Stderr.WriteString("\r\x1b[K" + truncate(s, termWidth(os.Stderr)-1))
			}
		}
	}()
	return func() {
		close(quit)
		<-done
	}
}

// termWidth returns the column count, or 0 when f is not a terminal.
func termWidth(f *os.File) int {
	var ws struct{ row, col, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(),
		syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0
	}
	if ws.col == 0 {
		return 80 // a terminal that does not know its own size
	}
	return int(ws.col)
}

func truncate(s string, width int) string {
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width < 1 {
		return ""
	}
	return string(r[:width-1]) + "…"
}

// fraction is done/total clamped to [0, 1]: files may appear after the count.
func fraction(done, total int64) float64 {
	if total <= 0 || done >= total {
		return 1
	}
	return float64(done) / float64(total)
}

func progressBar(frac float64, width int) string {
	filled := int(frac * float64(width))
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}
