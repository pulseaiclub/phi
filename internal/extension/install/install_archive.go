package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/phi/internal/extension/loader"

	"github.com/pulseaiclub/phi/internal/util/githubrelease"
)

// platformArchiveName returns the portable Lua source archive name:
// {name}_{version}.tar.gz. Version strips a leading v from the tag.
func platformArchiveName(project, tag string) (name, format string, err error) {
	ver := githubrelease.TagVersion(tag)
	if ver == "" {
		return "", "", errors.New("empty version in release tag")
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return "", "", errors.New("empty project name for release asset")
	}
	return fmt.Sprintf("%s_%s.tar.gz", project, ver), "tar.gz", nil
}

// pickPlatformAsset retains its old internal name for the update tests; the
// selected asset is now platform-independent Lua source.
func pickPlatformAsset(rel githubrelease.Release, project string) (githubrelease.Asset, string, error) {
	want, format, err := platformArchiveName(project, rel.TagName)
	if err != nil {
		return githubrelease.Asset{}, "", err
	}
	for _, asset := range rel.Assets {
		if asset.Name == want {
			return asset, format, nil
		}
	}
	return githubrelease.Asset{}, "", fmt.Errorf("no Lua source asset %q in release", want)
}

func findChecksumAsset(rel githubrelease.Release) (githubrelease.Asset, bool) {
	want := "checksums_" + githubrelease.TagVersion(rel.TagName) + ".txt"
	for _, a := range rel.Assets {
		if a.Name == want || a.Name == "checksums.txt" {
			return a, true
		}
	}
	return githubrelease.Asset{}, false
}

// unwrapExtractRoot returns the directory that contains phi.yaml.
// If the archive has a single top-level folder and no root manifest, use that folder.
func unwrapExtractRoot(dir string) (string, error) {
	if _, err := loader.ReadManifest(dir); err == nil {
		return dir, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var sub string
	for _, e := range entries {
		name := e.Name()
		if name == "." || name == ".." {
			continue
		}
		if strings.HasPrefix(name, ".") {
			continue
		}
		if sub != "" {
			return dir, nil // multiple entries; leave as-is
		}
		if !e.IsDir() {
			return dir, nil
		}
		sub = filepath.Join(dir, name)
	}
	if sub == "" {
		return dir, nil
	}
	if _, err := loader.ReadManifest(sub); err != nil {
		return dir, nil
	}
	return sub, nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to install symlink %s", rel)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
