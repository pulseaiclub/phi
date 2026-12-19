package job_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/job"
)

func TestParseRole(t *testing.T) {
	t.Run("builtin", func(t *testing.T) {
		for _, role := range []job.Role{job.RoleExplore, job.RoleWorker, job.RoleReview} {
			got, err := job.ParseRole(string(role))
			require.NoError(t, err)
			assert.Equal(t, role, got)
		}
	})

	t.Run("empty defaults to explore", func(t *testing.T) {
		got, err := job.ParseRole("")
		require.NoError(t, err)
		assert.Equal(t, job.RoleExplore, got)
	})

	t.Run("normalizes case and padding", func(t *testing.T) {
		got, err := job.ParseRole("  WORKER ")
		require.NoError(t, err)
		assert.Equal(t, job.RoleWorker, got)
	})

	t.Run("custom slugs", func(t *testing.T) {
		for _, slug := range []string{"code-reviewer", "plan", "a", "my_role2"} {
			got, err := job.ParseRole(slug)
			require.NoError(t, err, slug)
			assert.Equal(t, job.Role(slug), got)
		}
	})

	t.Run("rejects malformed slugs", func(t *testing.T) {
		for _, slug := range []string{"-lead", "has space", "ünicode", "toolong-" + string(make([]byte, 0)) + "000000000000000000000000000000000000000000000000000000000000000000000"} {
			_, err := job.ParseRole(slug)
			require.ErrorIs(t, err, job.ErrInvalid, slug)
		}
	})
}

func TestNormalizeRole(t *testing.T) {
	assert.Equal(t, job.RoleExplore, job.NormalizeRole(""))
	assert.Equal(t, job.RoleExplore, job.NormalizeRole("!!!"), "malformed legacy meta falls back to explore")
	assert.Equal(t, job.RoleWorker, job.NormalizeRole("Worker"))
	assert.Equal(t, job.Role("code-reviewer"), job.NormalizeRole("Code-Reviewer"), "custom slugs survive normalization")
}
