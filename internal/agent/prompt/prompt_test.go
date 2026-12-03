package prompt

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildAgentsEnabledToggle(t *testing.T) {
	with := Build("", nil, true, 4, nil)
	without := Build("", nil, false, 0, nil)

	require.Contains(t, with, "agent_spawn")
	require.Contains(t, with, "Sub-agents:")
	require.Contains(t, with, "At most 4 sub-agents run concurrently")
	require.NotContains(t, without, "agent_spawn")
	require.NotContains(t, without, "sub-agents run concurrently")
	require.Contains(t, without, "`find` / `grep` / `ls` yourself")
}

func TestBuildEditHashCopyIsUnambiguous(t *testing.T) {
	got := Build("", nil, false, 0, nil)
	require.Contains(t, got, "*** SM:EDIT path")
	require.Contains(t, got, "*** SM:FIND")
	require.NotContains(t, got, "Known path or exact symbol")
	require.NotContains(t, got, "creates a new file only")
	require.NotContains(t, got, "fails if it already exists")
	require.Contains(t, got, "`write` creates or overwrites")
	require.Contains(t, got, "Prefer cwd-relative paths")
}

func TestBuildDeclaresInstructionPriority(t *testing.T) {
	got := Build("", nil, false, 0, nil)

	require.Contains(t, got, "Instructions can conflict. Priority, highest first:")
	require.Contains(t, got, "safety constraints (never overridable)")
	require.Contains(t, got, "`priority` number in `<project_context>`")
	require.Contains(t, got, "the user's explicit instruction for this task")
}

func TestBuildMCPCatalog(t *testing.T) {
	none := Build("", nil, false, 0, nil)
	require.NotContains(t, none, "# MCP")
	require.NotContains(t, none, "External docs/URLs")
	got := Build("", nil, false, 0, []string{"browsermcp", "github"})
	require.Contains(t, got, "# MCP")
	require.Contains(t, got, "- browsermcp")
	require.Contains(t, got, "- github")
	require.Contains(t, got, "ls` on `mcp://")
	require.Contains(t, got, "read` on `mcp://<server>/tools/<tool>`")
	require.Contains(t, got, "write` to `mcp://<server>/tools/<tool>`")
	require.Contains(t, got, "`*` before a name = required")
	require.NotContains(t, got, `"properties"`)
	require.NotContains(t, got, "inputSchema")
}

// TestBuildUsesGivenCwd pins PP-03: the prompt describes the session's cwd and
// loads that workspace's instructions, not the process cwd's.
func TestBuildUsesGivenCwd(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, ".git"))
	mustWrite(t, filepath.Join(root, "AGENTS.md"), "workspace-local rule")
	nested := filepath.Join(root, "pkg", "deep")
	mustMkdir(t, nested)

	got := Build(nested, nil, false, 0, nil)
	require.Contains(t, got, "- Current directory: "+nested)
	require.Contains(t, got, "- Workspace: "+root)
	require.Contains(t, got, "workspace-local rule")
}

func TestBuildIgnoresProcessCwdWhenGivenACwd(t *testing.T) {
	processCwd, err := os.Getwd()
	require.NoError(t, err)

	got := Build(t.TempDir(), nil, false, 0, nil)
	require.NotContains(t, got, "- Current directory: "+processCwd)
	require.NotContains(t, got, "- Workspace: "+processCwd)
}

func TestBuildEmptyCwdFallsBackToProcessCwd(t *testing.T) {
	processCwd, err := os.Getwd()
	require.NoError(t, err)

	got := Build("", nil, false, 0, nil)
	require.Contains(t, got, "- Current directory: "+processCwd)
}

// TestWorkspaceDir pins the git-root lookup used for the Workspace line.
func TestWorkspaceDir(t *testing.T) {
	require.Empty(t, workspaceDir(""), "empty dir has no workspace")

	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, ".git"))
	nested := filepath.Join(root, "a", "b")
	mustMkdir(t, nested)

	require.Equal(t, root, workspaceDir(nested))
	require.Equal(t, root, workspaceDir(root))
}

// TestBuildSkillCatalogMergesRoots pins the priority order: every root
// contributes skills, and the first root wins a duplicate name.
func TestBuildSkillCatalogMergesRoots(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeSkill(t, first, "alpha", "from the first root")
	writeSkill(t, second, "alpha", "shadowed by the first root")
	writeSkill(t, second, "beta", "from the second root")

	got := Build("", []string{first, second}, false, 0, nil)

	require.Contains(t, got, "from the first root")
	require.Contains(t, got, "from the second root")
	require.NotContains(t, got, "shadowed by the first root")
}

// TestBuildSkillCatalogSkipsDisabledSkills pins the disable-model-invocation
// contract: the skill leaves the system prompt catalog but stays loadable, so
// the skills panel can still hand it to the model on request.
func TestBuildSkillCatalogSkipsDisabledSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "everyday", "always in the catalog")
	writeSkillFile(
		t,
		root,
		"manual-only",
		"---\nname: manual-only\ndescription: user-initiated only\ndisable-model-invocation: true\n---\nbody\n",
	)

	got := Build("", []string{root}, false, 0, nil)
	require.Contains(t, got, "always in the catalog")
	require.NotContains(t, got, "user-initiated only")
}

// TestBuildSkillCatalogDropsSectionWhenAllDisabled keeps the section heading
// from lingering with no entries under it.
func TestBuildSkillCatalogDropsSectionWhenAllDisabled(t *testing.T) {
	root := t.TempDir()
	writeSkillFile(
		t,
		root,
		"manual-only",
		"---\nname: manual-only\ndescription: user-initiated only\ndisable-model-invocation: true\n---\nbody\n",
	)

	got := Build("", []string{root}, false, 0, nil)
	require.NotContains(t, got, "# Skills")
}

// TestBuildSkillCatalogHonorsDisabledSkillsUnderAgentsRoot makes sure the key
// works for skills picked up from .agents/skills, not just skill_path.
func TestBuildSkillCatalogHonorsDisabledSkillsUnderAgentsRoot(t *testing.T) {
	cwd := t.TempDir()
	agentsRoot := filepath.Join(cwd, ".agents", "skills")
	writeSkillFile(
		t,
		agentsRoot,
		"manual-only",
		"---\nname: manual-only\ndescription: user-initiated only\ndisable-model-invocation: true\n---\nbody\n",
	)

	got := Build(cwd, []string{agentsRoot}, false, 0, nil)
	require.NotContains(t, got, "user-initiated only")
}

func writeSkillFile(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, name, "SKILL.md")
	mustMkdir(t, filepath.Dir(file))
	mustWrite(t, file, content)
}

func TestBuildCachesPromptSnapshot(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeSkill(t, root, "cached", "first description")

	first := Build(cwd, []string{root}, false, 0, nil)
	writeSkill(t, root, "cached", "second description")
	second := Build(cwd, []string{root}, false, 0, nil)

	require.Contains(t, first, "first description")
	require.Contains(t, second, "first description")
	require.NotContains(t, second, "second description")
}

func TestBuildCacheSeparatesWorktreesAndSkillRoots(t *testing.T) {
	firstRoot := t.TempDir()
	secondRoot := t.TempDir()
	firstCwd := t.TempDir()
	secondCwd := t.TempDir()
	writeSkill(t, firstRoot, "same-name", "first root")
	writeSkill(t, secondRoot, "same-name", "second root")
	mustWrite(t, filepath.Join(firstCwd, "AGENTS.md"), "first cwd")
	mustWrite(t, filepath.Join(secondCwd, "AGENTS.md"), "second cwd")

	first := Build(firstCwd, []string{firstRoot}, false, 0, nil)
	second := Build(secondCwd, []string{secondRoot}, false, 0, nil)

	require.Contains(t, first, "first cwd")
	require.Contains(t, first, "first root")
	require.NotContains(t, first, "second cwd")
	require.NotContains(t, first, "second root")
	require.Contains(t, second, "second cwd")
	require.Contains(t, second, "second root")
	require.NotContains(t, second, "first cwd")
	require.NotContains(t, second, "first root")
}

func TestBuildCacheIsConcurrentSafe(t *testing.T) {
	cwd := t.TempDir()
	const calls = 8
	results := make([]string, calls)
	var wg sync.WaitGroup
	wg.Add(calls)
	for i := range results {
		go func(i int) {
			defer wg.Done()
			results[i] = Build(cwd, nil, false, 0, nil)
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(results); i++ {
		require.Equal(t, results[0], results[i])
	}
}

func writeSkill(t *testing.T, root, name, description string) {
	t.Helper()
	file := filepath.Join(root, name, "SKILL.md")
	mustMkdir(t, filepath.Dir(file))
	mustWrite(t, file, "---\nname: "+name+"\ndescription: "+description+"\n---\nbody\n")
}

var benchmarkPromptResult string

func BenchmarkBuild(b *testing.B) {
	cwd, skillRoot := benchmarkPromptFixture(b)
	mcpServers := []string{"github", "browsermcp", "tapd"}

	b.Run("uncached-build", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkPromptResult = buildPrompt(cwd, []string{skillRoot}, true, 4, mcpServers)
		}
	})

	Build(cwd, []string{skillRoot}, true, 4, mcpServers)
	b.Run("cached-build", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkPromptResult = Build(cwd, []string{skillRoot}, true, 4, mcpServers)
		}
	})
}

func benchmarkPromptFixture(b *testing.B) (string, string) {
	b.Helper()
	root := b.TempDir()
	project := filepath.Join(root, "project")
	cwd := filepath.Join(project, "pkg")
	skillRoot := filepath.Join(root, "skills")
	require.NoError(b, os.MkdirAll(filepath.Join(project, ".git"), 0o755))
	require.NoError(b, os.MkdirAll(cwd, 0o755))
	require.NoError(
		b,
		os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte("project benchmark instructions\n"), 0o644),
	)
	for i := 0; i < 20; i++ {
		name := "skill-" + strconv.Itoa(i)
		file := filepath.Join(skillRoot, name, "SKILL.md")
		require.NoError(b, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(
			b,
			os.WriteFile(file, []byte("---\nname: "+name+"\ndescription: benchmark skill\n---\nbody\n"), 0o644),
		)
	}
	return cwd, skillRoot
}
