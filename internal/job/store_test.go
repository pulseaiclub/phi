package job

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Events go through a per-job cached handle; the lifecycle contract is that
// they land in order, survive the terminal close, and the store keeps working
// (reopening) if something logs after the close.
func TestFileStoreEventLifecycle(t *testing.T) {
	s, err := newFileStore(t.TempDir())
	require.NoError(t, err)

	meta, err := s.Create(Meta{ID: "job_1", Status: StatusStarting})
	require.NoError(t, err)
	require.NotEmpty(t, meta.Dir)

	for _, msg := range []string{"running", "tool grep", "tool read"} {
		require.NoError(t, s.AppendEvent("job_1", msg))
	}

	events, err := s.ReadEvents("job_1", 0)
	require.NoError(t, err)
	require.Len(t, events, 3)
	assert.Equal(t, "running", events[0].Message)
	assert.Equal(t, "tool read", events[2].Message)

	s.closeEvents("job_1")
	s.closeEvents("job_1") // idempotent

	// A late event (e.g. from recovery or a slow runner) reopens the handle.
	require.NoError(t, s.AppendEvent("job_1", "late"))
	events, err = s.ReadEvents("job_1", 0)
	require.NoError(t, err)
	require.Len(t, events, 4)
	assert.Equal(t, "late", events[3].Message)
}
