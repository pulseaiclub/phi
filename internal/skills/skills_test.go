package skills

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "test.skill")
	content := `---
name: Test Skill
description: This is a test skill
license: MIT
---
This is the instruction body.
It can have multiple lines.
`
	err := os.WriteFile(testFile, []byte(content), 0o644)
	assert.NoError(t, err)

	skill, err := Parse(testFile)
	assert.NoError(t, err)
	assert.NotNil(t, skill)
	assert.Equal(t, "Test Skill", skill.Name)
	assert.Equal(t, "This is a test skill", skill.Description)
	assert.Equal(t, "MIT", skill.License)
	assert.Equal(t, "This is the instruction body.\nIt can have multiple lines.", skill.Body)
	assert.Equal(t, testFile, skill.SkillFilePath)
	assert.Equal(t, filepath.Dir(testFile), skill.Path)
}

func TestParse_NoFrontmatter(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "test.skill")
	content := `Just some text without frontmatter.`
	err := os.WriteFile(testFile, []byte(content), 0o644)
	assert.NoError(t, err)

	_, err = Parse(testFile)
	assert.ErrorIs(t, err, ErrInvalidFrontmatter)
}

func TestParse_UnclosedFrontmatter(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "test.skill")
	content := `---
name: Incomplete
description: Missing closing delimiter
`
	err := os.WriteFile(testFile, []byte(content), 0o644)
	assert.NoError(t, err)

	_, err = Parse(testFile)
	assert.ErrorIs(t, err, ErrFrontmatterNotClosed)
}

func TestParse_InvalidYAML(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "test.skill")
	content := `---
name: "unclosed quote
---
body
`
	err := os.WriteFile(testFile, []byte(content), 0o644)
	assert.NoError(t, err)

	_, err = Parse(testFile)
	assert.ErrorIs(t, err, ErrInvalidYAML)
}

func TestFind(t *testing.T) {
	list := []*Skill{
		{Name: "Example Skill", Path: "/skills/example-skill"},
		{Name: "building-plugins", Path: "/skills/building-plugins"},
	}
	assert.Equal(t, "Example Skill", Find(list, "Example Skill").Name)
	assert.Equal(t, "Example Skill", Find(list, "example skill").Name)
	assert.Equal(t, "Example Skill", Find(list, "example-skill").Name)
	assert.Nil(t, Find(list, "missing"))
	assert.Nil(t, Find(nil, "x"))
}

func TestLoadSkills_NonExistentDir(t *testing.T) {
	skills, err := LoadSkills("/non/existent/directory")
	assert.NoError(t, err)
	assert.Nil(t, skills)
}

func TestLoadSkills_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	skills, err := LoadSkills(dir)
	assert.NoError(t, err)
	assert.Nil(t, skills)
}

func TestLoadSkills_SingleSkill(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	err := os.MkdirAll(skillDir, 0o755)
	assert.NoError(t, err)

	content := `---
name: My Skill
description: Does something useful
---
Follow these instructions when the task matches.
`
	err = os.WriteFile(filepath.Join(skillDir, SkillFileName), []byte(content), 0o644)
	assert.NoError(t, err)

	skills, err := LoadSkills(dir)
	assert.NoError(t, err)
	assert.Len(t, skills, 1)
	assert.Equal(t, "My Skill", skills[0].Name)
	assert.Equal(t, "Does something useful", skills[0].Description)
	assert.Equal(t, "Follow these instructions when the task matches.", skills[0].Body)
}

func TestLoadSkills_MultipleSkills(t *testing.T) {
	dir := t.TempDir()

	sk1 := filepath.Join(dir, "skill-a", SkillFileName)
	sk2 := filepath.Join(dir, "sub", "skill-b", SkillFileName)

	assert.NoError(t, os.MkdirAll(filepath.Dir(sk1), 0o755))
	assert.NoError(t, os.MkdirAll(filepath.Dir(sk2), 0o755))
	assert.NoError(t, os.WriteFile(sk1, []byte("---\nname: A\n---\nbody a"), 0o644))
	assert.NoError(t, os.WriteFile(sk2, []byte("---\nname: B\n---\nbody b"), 0o644))

	skills, err := LoadSkills(dir)
	assert.NoError(t, err)
	assert.Len(t, skills, 2)
}

func TestLoadSkills_SkipsNonSkillFiles(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	assert.NoError(t, os.MkdirAll(skillDir, 0o755))
	assert.NoError(t, os.WriteFile(filepath.Join(skillDir, SkillFileName), []byte("---\nname: OK\n---\nbody"), 0o644))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "readme.md"), []byte("not a skill"), 0o644))

	skills, err := LoadSkills(dir)
	assert.NoError(t, err)
	assert.Len(t, skills, 1)
}

func TestParse_FoldedDescription(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "SKILL.md")
	content := `---
name: collect-and-rank
description: >-
  排行榜：收集候选与指标。
  Use when the user wants a leaderboard.
---
Do the work.
`
	assert.NoError(t, os.WriteFile(testFile, []byte(content), 0o644))
	skill, err := Parse(testFile)
	assert.NoError(t, err)
	assert.Equal(t, "collect-and-rank", skill.Name)
	assert.Contains(t, skill.Description, "排行榜")
	assert.Contains(t, skill.Description, "leaderboard")
	assert.Equal(t, "Do the work.", skill.Body)
}

func TestLoadSkills_SkipsInvalidSkill(t *testing.T) {
	dir := t.TempDir()
	okDir := filepath.Join(dir, "ok")
	badDir := filepath.Join(dir, "bad")
	assert.NoError(t, os.MkdirAll(okDir, 0o755))
	assert.NoError(t, os.MkdirAll(badDir, 0o755))
	assert.NoError(t, os.WriteFile(filepath.Join(okDir, SkillFileName), []byte("---\nname: OK\n---\nbody"), 0o644))
	assert.NoError(t, os.WriteFile(filepath.Join(badDir, SkillFileName), []byte("not a skill"), 0o644))

	list, err := LoadSkills(dir)
	assert.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, "OK", list[0].Name)
}

func TestParse_DisableModelInvocation(t *testing.T) {
	tests := []struct {
		name string
		line string
		want bool
	}{
		{"true", "disable-model-invocation: true", true},
		{"true uppercase", "disable-model-invocation: TRUE", true},
		{"true quoted", `disable-model-invocation: "true"`, true},
		{"false", "disable-model-invocation: false", false},
		{"no", "disable-model-invocation: no", false},
		{"yes", "disable-model-invocation: yes", false},
		{"empty", `disable-model-invocation: ""`, false},
		{"garbage", "disable-model-invocation: definitely", false},
		{"absent", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fm := "---\nname: s\n"
			if tc.line != "" {
				fm += tc.line + "\n"
			}
			file := filepath.Join(t.TempDir(), SkillFileName)
			require.NoError(t, os.WriteFile(file, []byte(fm+"---\nbody\n"), 0o644))

			skill, err := Parse(file)
			require.NoError(t, err)
			assert.Equal(t, tc.want, skill.DisableModelInvocation)
		})
	}
}

func TestLoadSkills_KeepsDisabledSkillInTheList(t *testing.T) {
	dir := t.TempDir()
	hidden := filepath.Join(dir, "hidden")
	require.NoError(t, os.MkdirAll(hidden, 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(hidden, SkillFileName),
		[]byte("---\nname: hidden\ndisable-model-invocation: true\n---\nbody\n"),
		0o644,
	))

	list, err := LoadSkills(dir)
	require.NoError(t, err)
	require.Len(t, list, 1, "filtering belongs to the catalog, not the loader")
	assert.True(t, list[0].DisableModelInvocation)
	assert.Same(t, list[0], Find(list, "hidden"), "an explicit pick must still resolve")
}

func TestToPromptMarkdown_SkipsDisableModelInvocation(t *testing.T) {
	list := []*Skill{
		{Name: "shown", Description: "visible", SkillFilePath: "/a/SKILL.md"},
		{Name: "hidden", Description: "invisible", SkillFilePath: "/b/SKILL.md", DisableModelInvocation: true},
	}

	result := ToPromptMarkdown(list)
	assert.Contains(t, result, "### shown")
	assert.NotContains(t, result, "hidden")

	all := []*Skill{
		{Name: "hidden", Description: "invisible", SkillFilePath: "/b/SKILL.md", DisableModelInvocation: true},
	}
	assert.Empty(t, ToPromptMarkdown(all), "a fully filtered catalog is empty, so the prompt drops the section")
}

func TestToPromptMarkdown_Empty(t *testing.T) {
	assert.Empty(t, ToPromptMarkdown(nil))
	assert.Empty(t, ToPromptMarkdown([]*Skill{}))
}

func TestToPromptMarkdown_Single(t *testing.T) {
	skills := []*Skill{
		{
			Name:          "Test Skill",
			Description:   "A test skill description",
			SkillFilePath: "/home/user/.phi/skills/test-skill/SKILL.md",
		},
	}

	result := ToPromptMarkdown(skills)
	assert.Contains(t, result, "### Test Skill")
	assert.Contains(t, result, "A test skill description")
	assert.Contains(t, result, "`skills://Test%20Skill`")
	assert.NotContains(t, result, skills[0].SkillFilePath)
}

func TestToPromptMarkdown_Multiple(t *testing.T) {
	skills := []*Skill{
		{Name: "Skill One", Description: "First", SkillFilePath: "/a/SKILL.md"},
		{Name: "Skill Two", Description: "Second", SkillFilePath: "/b/SKILL.md"},
	}

	result := ToPromptMarkdown(skills)
	assert.Contains(t, result, "### Skill One")
	assert.Contains(t, result, "### Skill Two")
	assert.Contains(t, result, "First")
	assert.Contains(t, result, "Second")

	// A nameless skill renders under its directory name, matching the palette.
	nameless := []*Skill{{Description: "No name", Path: "/x/from-dir", SkillFilePath: "/x/from-dir/SKILL.md"}}
	assert.Contains(t, ToPromptMarkdown(nameless), "### from-dir")
}

func TestLoadAll_FirstRootWinsDuplicateNames(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeSkillDir(t, first, "alpha", "from the first root")
	writeSkillDir(t, second, "alpha", "shadowed")
	writeSkillDir(t, second, "beta", "second root")

	writeSkillDir(t, second, "Alpha", "shadowed by case")
	list := LoadAll([]string{first, second})
	require.Len(t, list, 2, "matching is case-insensitive, so Alpha also loses to alpha")
	assert.Equal(t, "from the first root", skillDescription(t, list, "alpha"))
	assert.Equal(t, "second root", skillDescription(t, list, "beta"))
	assert.NotContains(t, descriptions(list), "shadowed")
}

func TestLoadAll_SkipsMissingAndBlankRoots(t *testing.T) {
	dir := t.TempDir()
	writeSkillDir(t, dir, "only", "the only one")

	assert.Empty(t, LoadAll(nil))
	assert.Empty(t, LoadAll([]string{""}))
	assert.Empty(t, LoadAll([]string{"/does/not/exist"}))
	assert.Len(t, LoadAll([]string{"", "/does/not/exist", dir}), 1)
}

func TestDisplayName_FallsBackToDirectoryName(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "from-dir", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
	require.NoError(t, os.WriteFile(file, []byte("---\ndescription: no name here\n---\nbody\n"), 0o644))

	list := LoadAll([]string{dir})
	require.Len(t, list, 1)
	assert.Equal(t, "from-dir", DisplayName(list[0]))
	assert.Empty(t, DisplayName(nil))
}

func writeSkillDir(t *testing.T, root, name, description string) {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\nbody\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, SkillFileName), []byte(content), 0o644))
}

func skillDescription(t *testing.T, list []*Skill, name string) string {
	t.Helper()
	for _, s := range list {
		if DisplayName(s) == name {
			return s.Description
		}
	}
	require.FailNowf(t, "skill not loaded", "want a skill named %q", name)
	return ""
}

func descriptions(list []*Skill) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.Description)
	}
	return out
}

func TestSkillURL(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, SkillFileName)
	const instructions = "---\nname: Team: Review/Docs\n---\nbody"
	require.NoError(t, os.WriteFile(file, []byte(instructions), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "refs"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "refs", "a b.md"), []byte("bundled notes"), 0o600))
	s, err := Parse(file)
	require.NoError(t, err)
	require.Equal(t, "skills://Team:%20Review%2FDocs", s.URL())
	for _, tc := range []struct{ suffix, want string }{
		{"", instructions},
		{"/refs/a%20b.md", "bundled notes"},
	} {
		t.Run(s.URL()+tc.suffix, func(t *testing.T) {
			f, err := OpenURL([]*Skill{s}, s.URL()+tc.suffix)
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, f.Close()) })
			b, err := io.ReadAll(f)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(b))
		})
	}
}

func TestOpenURLRejectsInvalidTargets(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "demo", "example")
	list := LoadAll([]string{root})

	testcases := []struct {
		raw     string
		wantErr string
	}{
		{"file://demo", "expected skills://"},
		{"skills://", "expected skills://"},
		{"skills://demo?query", "without a query or fragment"},
		{"skills://demo#frag", "without a query or fragment"},
		{"skills://missing", `unknown skill "missing"`},
		{"skills://demo/%", "invalid URL escape"},
		{"skills://demo//outside.txt", `invalid skill file "/outside.txt"`},
		{"skills://demo/../outside.txt", `invalid skill file "../outside.txt"`},
		{"skills://demo/%2e%2e%2foutside.txt", `invalid skill file "../outside.txt"`},
		{"skills://demo/..%5coutside.txt", `invalid skill file "..\\outside.txt"`},
	}

	for _, tc := range testcases {
		t.Run(tc.raw, func(t *testing.T) {
			f, err := OpenURL(list, tc.raw)
			require.ErrorContains(t, err, tc.wantErr)
			assert.Nil(t, f)
		})
	}
	_, err := OpenURL(list, "skills://demo/missing.txt")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestOpenURLRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "demo", "example")
	outside := filepath.Join(root, "outside.txt")
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0o600))
	link := filepath.Join(root, "demo", "link")
	require.NoError(t, os.Symlink("../outside.txt", link))
	// An ordinary open succeeds: this link exists and is not dangling.
	b, err := os.ReadFile(link)
	require.NoError(t, err)
	require.Equal(t, "outside", string(b))
	f, err := OpenURL(LoadAll([]string{root}), "skills://demo/link")
	var pathErr *os.PathError
	require.ErrorAs(t, err, &pathErr)
	assert.NotErrorIs(t, err, os.ErrNotExist)
	assert.Nil(t, f)
}
