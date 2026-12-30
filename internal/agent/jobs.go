package agent

import (
	"errors"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
)

// NewJobManager creates a process-level job manager whose runner drives child Engines.
func NewJobManager(
	root string,
	models map[job.Role]core.ModelConfig,
	opts ...job.Option,
) (*job.Manager, error) {
	if root == "" {
		return nil, errors.New("agent: jobs root is required")
	}
	opts = append(opts, job.WithRoleModels(models))
	return job.New(root, NewEngineRunner(nil), opts...)
}
