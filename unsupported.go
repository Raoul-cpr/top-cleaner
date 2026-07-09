//go:build !darwin

// top-cleaner reads macOS-specific interfaces (vm_stat, sysctl, APFS block
// accounting) and its cache registry names macOS paths. Rather than fail to
// compile elsewhere — which would make `go install` print a wall of type
// errors — it builds everywhere and refuses at startup.
package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	fmt.Fprintf(os.Stderr,
		"top-cleaner supports macOS only (this is %s/%s).\n"+
			"Disk sizing, memory stats and the cache registry are all macOS-specific.\n",
		runtime.GOOS, runtime.GOARCH)
	os.Exit(1)
}
