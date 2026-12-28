package prompt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildAgentsEnabledToggle(t *testing.T) {
	with := Build("", nil, true, "`explore` (default) — recon", 4, nil)
	without := Build("", nil, false, "", 0, nil)

	require.Contains(t, with, "agent_spawn")
	require.Contains(t, with, "Sub-agents: `explore` (default) — recon.")
	require.Contains(t, with, "At most 4 sub-agents run concurrently")
	require.NotContains(t, with, "Sub-agents: .", "an empty catalog must hide the role list, not render a blank")
	require.NotContains(t, without, "agent_spawn")
	require.NotContains(t, without, "sub-agents run concurrently")
	require.Contains(t, without, "`find` / `grep` / `ls` yourself")
}

func TestBuildAgentsCatalog(t *testing.T) {
	got := Build("", nil, true, "`explore` (default) — recon, `planner` — plans changes", 4, nil)
	require.Contains(t, got, "Sub-agents: `explore` (default) — recon, `planner` — plans changes.")
	require.NotContains(t, got, "may edit a scoped, self-contained task and verify",
		"the builtin role blurbs are gone; the catalog is data")
}

func TestBuildEditHashCopyIsUnambiguous(t *testing.T) {
	got := Build("", nil, false, "", 0, nil)
	require.Contains(t, got, "*** SM:EDIT path")
	require.Contains(t, got, "*** SM:FIND")
	require.NotContains(t, got, "Known path or exact symbol")
	require.NotContains(t, got, "creates a new file only")
	require.NotContains(t, got, "fails if it already exists")
	require.Contains(t, got, "`write` creates or overwrites")
	require.Contains(t, got, "Prefer cwd-relative paths")
}

func TestBuildDeclaresInstructionPriority(t *testing.T) {
	got := Build("", nil, false, "", 0, nil)

	require.Contains(t, got, "Instructions can conflict. Priority, highest first:")
	require.Contains(t, got, "safety constraints (never overridable)")
	require.Contains(t, got, "`priority` number in `<project_context>`")
	require.Contains(t, got, "the user's explicit instruction for this task")
}

func TestBuildMCPCatalog(t *testing.T) {
	none := Build("", nil, false, "", 0, nil)
	require.NotContains(t, none, "# MCP")
	require.NotContains(t, none, "External docs/URLs")
	got := Build("", nil, false, "", 0, []string{"browsermcp", "github"})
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

	got := Build(nested, nil, false, "", 0, nil)
	require.Contains(t, got, "- Current directory: "+nested)
	require.Contains(t, got, "- Workspace: "+root)
	require.Contains(t, got, "workspace-local rule")
}

func TestBuildIgnoresProcessCwdWhenGivenACwd(t *testing.T) {
	processCwd, err := os.Getwd()
	require.NoError(t, err)

	got := Build(t.TempDir(), nil, false, "", 0, nil)
	require.NotContains(t, got, "- Current directory: "+processCwd)
	require.NotContains(t, got, "- Workspace: "+processCwd)
}

func TestBuildEmptyCwdFallsBackToProcessCwd(t *testing.T) {
	processCwd, err := os.Getwd()
	require.NoError(t, err)

	got := Build("", nil, false, "", 0, nil)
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

	got := Build("", []string{first, second}, false, "", 0, nil)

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

	got := Build("", []string{root}, false, "", 0, nil)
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

	got := Build("", []string{root}, false, "", 0, nil)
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

	got := Build(cwd, []string{agentsRoot}, false, "", 0, nil)
	require.NotContains(t, got, "user-initiated only")
}

func TestBuildResponseMode(t *testing.T) {
	for _, mode := range []string{"", "standard", "STANDARD", "garbage", "  "} {
		got := BuildWithResponseStyle("", nil, false, "", 0, nil, mode)
		require.NotContains(t, got, "Reply mode:", "mode %q should use the default", mode)
		require.Contains(t, got, "Keep replies concise.")
	}

	for _, mode := range []string{"brief", "detailed", "critical"} {
		got := BuildWithResponseStyle("", nil, false, "", 0, nil, mode)
		require.Contains(t, got, "Reply mode: "+mode)
		require.NotContains(t, got, "Keep replies concise.")
	}
}

func writeSkillFile(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, name, "SKILL.md")
	mustMkdir(t, filepath.Dir(file))
	mustWrite(t, file, content)
}

func writeSkill(t *testing.T, root, name, description string) {
	t.Helper()
	file := filepath.Join(root, name, "SKILL.md")
	mustMkdir(t, filepath.Dir(file))
	mustWrite(t, file, "---\nname: "+name+"\ndescription: "+description+"\n---\nbody\n")
}
