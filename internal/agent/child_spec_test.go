package agent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func TestSpecForRoleExplore(t *testing.T) {
	spec := agent.SpecForRole(job.RoleExplore, nil, nil)
	assert.Equal(t, job.RoleExplore, spec.Role)
	assert.Contains(t, spec.Hint, "explore sub-agent")
	assert.Contains(t, spec.Hint, "cannot modify files")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["read"])
	assert.True(t, names["bash"])
	assert.False(t, names["write"])
	assert.False(t, names["edit"])
	assert.False(t, names["agent_spawn"])
}

func TestSpecForRoleWorker(t *testing.T) {
	spec := agent.SpecForRole(job.RoleWorker, nil, nil)
	assert.Equal(t, job.RoleWorker, spec.Role)
	assert.Contains(t, spec.Hint, "worker sub-agent")
	assert.Contains(t, spec.Hint, "cannot spawn further agents")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["write"])
	assert.True(t, names["edit"])
	assert.True(t, names["read"])
	assert.False(t, names["agent_spawn"])
}

func TestSpecForRoleReview(t *testing.T) {
	spec := agent.SpecForRole(job.RoleReview, nil, nil)
	assert.Equal(t, job.RoleReview, spec.Role)
	assert.Contains(t, spec.Hint, "review sub-agent")
	assert.NotContains(t, spec.Hint, "allowlisted")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["bash"])
	assert.True(t, names["grep"])
	assert.False(t, names["write"])
}

func TestSpecForRoleReadUsesSessionSkillPaths(t *testing.T) {
	root := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\n---\nchild skill"), 0o600),
	)
	for _, role := range []job.Role{job.RoleExplore, job.RoleReview, job.RoleWorker} {
		t.Run(string(role), func(t *testing.T) {
			tools := tooldef.NewRegistry(agent.SpecForRole(role, nil, []string{root}).Tools)
			res, err := tools["read"].Run(t.Context(), json.RawMessage(`{"path":"skills://demo"}`))
			require.NoError(t, err)
			assert.Contains(t, res.Content, "child skill")
		})
	}
}

func TestSpecForRoleEmptyDefaultsExplore(t *testing.T) {
	spec := agent.SpecForRole("", nil, nil)
	assert.Equal(t, job.RoleExplore, spec.Role)
}

// TestSpecForRoleCustomRole pins that a role defined only by a custom spec
// file flows through SpecForRole (parse accepts slugs; the spec supplies the
// prompt) — here without any spec file, so explore remains the fallback.
func TestSpecForRoleCustomRoleFallsBackWithoutSpec(t *testing.T) {
	spec := agent.SpecForRole("code-reviewer", nil, nil)
	assert.Equal(t, job.RoleExplore, spec.Role)
}

func TestSpecForRoleCustomSpecDir(t *testing.T) {
	dir := t.TempDir()
	specMD := "---\nname: planner\ndescription: plans changes\ntools: [read, bash, edit]\n---\n\nPlan before touching code.\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "planner.md"), []byte(specMD), 0o600))

	spec := agent.SpecForRole("planner", []string{dir}, nil)
	assert.Equal(t, job.Role("planner"), spec.Role)
	assert.Equal(t, "Plan before touching code.", spec.Hint)
	names := toolNameSet(spec.Tools)
	assert.True(t, names["read"])
	assert.True(t, names["edit"])
	assert.False(t, names["write"], "edit is additive; write must stay excluded")
}

func toolNameSet(list []tooldef.Tool) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, tool := range list {
		m[tool.Definition.Name] = true
	}
	return m
}
