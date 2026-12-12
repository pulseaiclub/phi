package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMilestoneGatedByEnv(t *testing.T) {
	out := runMilestoneCaptured(t, "gated-off")
	require.Empty(t, out)

	t.Setenv("PHI_STARTUP", "1")
	out = runMilestoneCaptured(t, "gated-on")
	require.Regexp(t, `startup: gated-on\s+\d`, out)
}

// runMilestoneCaptured runs milestone with stderr swapped for a pipe and
// returns whatever was written.
func runMilestoneCaptured(t *testing.T, name string) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	orig := os.Stderr
	os.Stderr = w
	milestone(name)
	os.Stderr = orig
	require.NoError(t, w.Close())
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	require.NoError(t, r.Close())
	return string(buf[:n])
}
