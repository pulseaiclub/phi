// Startup milestones measure the launch path (config load, terminal init,
// controller assembly, engine build) for regression work. Enabled by
// PHI_STARTUP=1; output goes to stderr so it survives TUI teardown and stays
// out of the transcript.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// startupStart is package-var init time, close to process start.
var startupStart = time.Now()

// milestone prints the wall-clock time since process start when PHI_STARTUP=1.
func milestone(name string) {
	v := os.Getenv("PHI_STARTUP")
	if v != "1" && !strings.EqualFold(v, "true") {
		return
	}
	fmt.Fprintf(os.Stderr, "startup: %-16s %s\n", name, time.Since(startupStart).Round(time.Microsecond))
}
