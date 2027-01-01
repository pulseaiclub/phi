package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGitSource(t *testing.T) {
	for _, tc := range []struct {
		source, repo, version string
	}{
		{"https://example.com/acme/plugin.git", "https://example.com/acme/plugin.git", ""},
		{"https://example.com:8443/acme/plugin@release/v1", "https://example.com:8443/acme/plugin", "release/v1"},
		{"https://example.com/acme/plugin%40tools@nightly@1", "https://example.com/acme/plugin%40tools", "nightly@1"},
		{"github:acme/plugin@v1", "https://github.com/acme/plugin.git", "v1"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			repo, version, err := parseGitSource(tc.source)
			require.NoError(t, err)
			assert.Equal(t, tc.repo, repo)
			assert.Equal(t, tc.version, version)
		})
	}

	for _, source := range []string{
		"https://user:secret@example.com/acme/plugin@v1",
		"https://secret@example.com/acme/plugin",
		"https://example.com/acme/plugin?token=secret@v1",
		"https://example.com/acme/plugin#secret",
		"https://example.com/acme/plugin@",
		"https://example.com",
		"https:///acme/plugin",
		"http://localhost/acme/plugin",
		"ssh://example.com/acme/plugin",
		"file:///acme/plugin",
		"ext::git clone plugin",
		"github:acme",
		"github:acme/..",
		"github:acme/plugin/extra",
	} {
		_, _, err := parseGitSource(source)
		require.Errorf(t, err, "source %q", source)
		assert.NotContains(t, err.Error(), "secret")
	}
}

func TestCheckoutRejectsNonHTTPS(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "plugin")
	for _, source := range []string{"file:///local/plugin", "https://user:secret@example.com/plugin"} {
		commit, err := checkout(t.Context(), source, dst)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "secret")
		assert.Empty(t, commit)
		assert.NoDirExists(t, dst)
	}
}

func TestCheckoutGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		cmd.Env = gitEnv("file")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s: %s", args, out)
		return strings.TrimSpace(string(out))
	}
	git("init", "--initial-branch=trunk", "--template=")
	git("config", "user.name", "Plugin Test")
	git("config", "user.email", "test@example.com")
	file := filepath.Join(repo, "plugin.lua")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	git("add", "plugin.lua")
	git("commit", "-m", "old")
	old := git("rev-parse", "HEAD")
	git("tag", "-a", "release/v1", "-m", "annotated")
	tagObject := git("rev-parse", "refs/tags/release/v1")
	git("tag", "lightweight")
	git("tag", "unicode\u00a0")
	fakeSHA := strings.Repeat("a", 40)
	git("tag", fakeSHA)
	git("tag", "refs/tags/not-exact")
	require.NoError(t, os.WriteFile(file, []byte("new"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".gitmodules"), []byte(
		"[submodule \"vendor\"]\n\tpath = vendor\n\turl = "+filepath.ToSlash(repo)+"\n",
	), 0o600))
	git("add", ".gitmodules")
	git("update-index", "--add", "--cacheinfo", "160000,"+old+",vendor")
	git("commit", "-am", "new")
	latest := git("rev-parse", "HEAD")
	git("branch", "release/v1")
	git("tag", "blob", git("rev-parse", "HEAD:plugin.lua"))

	for _, tc := range []struct {
		name, version, commit, content string
	}{
		{"default branch", "", latest, "new"},
		{"annotated tag not branch", "release/v1", old, "old"},
		{"lightweight tag", "lightweight", old, "old"},
		{"exact Unicode tag", "unicode\u00a0", old, "old"},
		{"full SHA", strings.ToUpper(old), old, "old"},
		{"full SHA must name a commit", tagObject, "", ""},
		{"branch only", "trunk", "", ""},
		{"missing tag", "missing", "", ""},
		{"wrong case", "Release/v1", "", ""},
		{"no DWIM tag lookup", "not-exact", "", ""},
		{"SHA must not become tag", fakeSHA, "", ""},
		{"no abbreviated SHA", old[:12], "", ""},
		{"no revision operators", "lightweight^{}", "", ""},
		{"no option injection", "--help", "", ""},
		{"tag must resolve to a commit", "blob", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "plugin")
			commit, err := checkoutGit(t.Context(), repo, dst, tc.version, "file")
			if tc.commit == "" {
				require.Error(t, err)
				assert.Empty(t, commit)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.commit, commit)
			content, err := os.ReadFile(filepath.Join(dst, "plugin.lua"))
			require.NoError(t, err)
			assert.Equal(t, tc.content, string(content))
			_, err = os.Lstat(filepath.Join(dst, ".git"))
			assert.ErrorIs(t, err, os.ErrNotExist)
			assert.NoFileExists(t, filepath.Join(dst, "vendor", "plugin.lua"))
		})
	}
}
