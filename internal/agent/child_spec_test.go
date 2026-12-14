package agent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/specialist"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// builtinSpec resolves a built-in specialist manifest the way agent_spawn
// does, then maps its tool entries to concrete tools.
func builtinSpec(t *testing.T, name string) agent.ChildSpec {
	t.Helper()
	reg, err := specialist.Load()
	require.NoError(t, err)
	m, err := reg.Resolve(name)
	require.NoError(t, err)
	tools, err := specialist.SpecTools(m.Tools)
	require.NoError(t, err)
	return agent.ChildSpec{Name: m.Name, Tools: tools, Hint: m.Prompt}
}

func TestBuiltinExploreSpec(t *testing.T) {
	spec := builtinSpec(t, "explore")
	assert.Equal(t, "explore", spec.Name)
	assert.Contains(t, spec.Hint, "explore sub-agent")
	assert.Contains(t, spec.Hint, "cannot modify files")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["read"])
	assert.True(t, names["bash"])
	assert.False(t, names["write"])
	assert.False(t, names["edit"])
	assert.False(t, names["agent_spawn"])
}

func TestBuiltinWorkerSpec(t *testing.T) {
	spec := builtinSpec(t, "worker")
	assert.Equal(t, "worker", spec.Name)
	assert.Contains(t, spec.Hint, "worker sub-agent")
	assert.Contains(t, spec.Hint, "cannot spawn further agents")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["write"])
	assert.True(t, names["edit"])
	assert.True(t, names["read"])
	assert.False(t, names["agent_spawn"])
}

func TestBuiltinReviewSpec(t *testing.T) {
	spec := builtinSpec(t, "review")
	assert.Equal(t, "review", spec.Name)
	assert.Contains(t, spec.Hint, "review sub-agent")
	names := toolNameSet(spec.Tools)
	assert.True(t, names["bash"])
	assert.True(t, names["grep"])
	assert.False(t, names["write"])
}

func TestSpecToolsReadUsesSessionSkillPaths(t *testing.T) {
	root := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\n---\nchild skill"), 0o600),
	)
	for _, name := range []string{"explore", "review", "worker"} {
		t.Run(name, func(t *testing.T) {
			reg, err := specialist.Load()
			require.NoError(t, err)
			m, err := reg.Resolve(name)
			require.NoError(t, err)
			tools, err := specialist.SpecTools(m.Tools, root)
			require.NoError(t, err)
			registry := tooldef.NewRegistry(tools)
			res, err := registry["read"].Run(t.Context(), json.RawMessage(`{"path":"skills://demo"}`))
			require.NoError(t, err)
			assert.Contains(t, res.Content, "child skill")
		})
	}
}

func TestSpecToolsEmptyDefaultsReadOnly(t *testing.T) {
	tools, err := specialist.SpecTools(nil)
	require.NoError(t, err)
	names := toolNameSet(tools)
	assert.True(t, names["read"])
	assert.True(t, names["bash"])
	assert.False(t, names["write"])
}

func TestSpecToolsDedupesAndOrders(t *testing.T) {
	tools, err := specialist.SpecTools([]string{"edit", "bash", "read-only"})
	require.NoError(t, err)
	names := toolNameSet(tools)
	assert.Len(t, tools, 7)
	assert.True(t, names["write"])
	assert.True(t, names["bash"])
}

func TestSpecToolsUnknownEntry(t *testing.T) {
	_, err := specialist.SpecTools([]string{"teleport"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown tool "teleport"`)
}

func TestSpecToolsIndividualIds(t *testing.T) {
	tools, err := specialist.SpecTools([]string{"read", "grep"})
	require.NoError(t, err)
	names := toolNameSet(tools)
	assert.True(t, names["read"])
	assert.True(t, names["grep"])
	assert.Len(t, tools, 2)
}

func TestChildToolsNeverIncludeAgent(t *testing.T) {
	reg, err := specialist.Load()
	require.NoError(t, err)
	for _, name := range reg.Names() {
		m, err := reg.Resolve(name)
		require.NoError(t, err)
		tools, err := specialist.SpecTools(m.Tools)
		require.NoError(t, err)
		for _, tool := range tools {
			assert.NotContains(t, tool.Definition.Name, "agent_", name)
		}
	}
}

func toolNameSet(list []tooldef.Tool) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, tool := range list {
		m[tool.Definition.Name] = true
	}
	return m
}
