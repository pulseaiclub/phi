package install

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/util/githubrelease"
)

func TestPlatformArchiveName(t *testing.T) {
	t.Parallel()
	name, format, err := platformArchiveName("greet", "v1.2.3")
	require.NoError(t, err)
	assert.Equal(t, "tar.gz", format)
	assert.Equal(t, "greet_1.2.3.tar.gz", name)
}

func TestPickPlatformAssetExact(t *testing.T) {
	t.Parallel()
	want, _, err := platformArchiveName("greet", "v1.0.0")
	require.NoError(t, err)
	rel := githubrelease.Release{
		TagName: "v1.0.0",
		Assets: []githubrelease.Asset{
			{Name: "greet_1.0.0_linux_amd64.tar.gz"},
			{Name: want, BrowserDownloadURL: "https://example.test/" + want},
		},
	}
	got, format, err := pickPlatformAsset(rel, "greet")
	require.NoError(t, err)
	assert.Equal(t, want, got.Name)
	assert.Equal(t, "tar.gz", format)
}

func TestPickPlatformAssetRejectsNativeArchive(t *testing.T) {
	t.Parallel()
	rel := githubrelease.Release{
		TagName: "v1.0.0",
		Assets:  []githubrelease.Asset{{Name: "greet_1.0.0_linux_amd64.tar.gz"}},
	}
	_, _, err := pickPlatformAsset(rel, "greet")
	require.ErrorContains(t, err, "no Lua source asset")
}
