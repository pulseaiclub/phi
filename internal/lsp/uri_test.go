package lsp

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestURIRoundTrip(t *testing.T) {
	t.Parallel()
	paths := []string{"/home/user/project/main.go", "/home/user/my project/a b.go", "/tmp/weird#name$x.go"}
	if runtime.GOOS == "windows" {
		paths = []string{`C:\Users\me\main.go`}
	}
	for _, p := range paths {
		uri := pathToURI(p)
		assert.True(t, strings.HasPrefix(uri, "file://"), "pathToURI(%q) = %q, want a file uri", p, uri)
		assert.NotContains(t, uri, " ", "spaces must be percent-encoded: %q", uri)
		got, err := uriToPath(uri)
		require.NoError(t, err)
		assert.Equal(t, filepath.Clean(p), filepath.Clean(got), "round trip %q -> %q -> %q", p, uri, got)
	}
}

func TestURIToPathRejectsNonFileSchemes(t *testing.T) {
	t.Parallel()
	_, err := uriToPath("https://example.com/x.go")
	require.Error(t, err, "non-file uris must be rejected, not mangled into paths")

	// A bare path is tolerated: diagnostics URIs have arrived un-schemed
	// from buggy servers before.
	got, err := uriToPath("/plain/path.go")
	require.NoError(t, err)
	assert.Equal(t, filepath.FromSlash("/plain/path.go"), got)
}

func TestURIToPathRejectsGarbage(t *testing.T) {
	t.Parallel()
	_, err := uriToPath("file://%zz")
	require.Error(t, err, "unparseable uris surface an error instead of a zero path")
}

// Servers publish diagnostics with percent-encoded or uncleaned URIs; the
// stored key must still match pathToURI lookups.
func TestCanonicalURI(t *testing.T) {
	t.Parallel()
	assert.Equal(t, pathToURI("/a/b.go"), canonicalURI(pathToURI("/a/./b.go")), "dot segments are cleaned")
	assert.Equal(t, pathToURI("/a/b.go"), canonicalURI(pathToURI("/a/../a/b.go")), "parent segments are resolved")
	assert.Equal(t, "/a/b.go", canonicalURI("/a/b.go"), "non-file strings pass through untouched")
	assert.Equal(t, "untitled:Untitled-1", canonicalURI("untitled:Untitled-1"), "non-file schemes are untouched")

	// Windows drive letters are case-insensitive on disk but compared
	// verbatim in our maps, so lower-case drives are pinned to upper case.
	assert.Equal(t, "file:///C:/x/y.go", canonicalURI("file:///c:/x/y.go"))
	assert.Equal(t, "file:///C:/x/y.go", canonicalURI("file:///C:/x/y.go"))
}
