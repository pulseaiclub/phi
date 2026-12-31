package discover

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Package struct {
	Name string
	Root string
}

var packageNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// Discover enumerates the loadable packages under a plugins root: every
// subdirectory with an src/<name>/init.lua entry is one package named after
// its directory. The sdk/ library root and directories without an entry file
// are skipped, so dropping a plugin into the root is enough. A missing root
// yields no packages.
func Discover(root string) ([]Package, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read plugins root %s: %w", root, err)
	}
	packages := make([]Package, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		entryFile := filepath.Join(root, entry.Name(), "src", entry.Name(), "init.lua")
		if _, err := os.Stat(entryFile); err != nil {
			continue
		}
		packages = append(packages, Package{Name: entry.Name(), Root: entry.Name()})
	}
	return packages, nil
}

func Validate(packages []Package) error {
	seen := make(map[string]struct{}, len(packages))
	for i, pkg := range packages {
		if strings.TrimSpace(pkg.Name) == "" {
			return fmt.Errorf("package %d: name is required", i)
		}
		if !packageNamePattern.MatchString(pkg.Name) {
			return fmt.Errorf("package %d: invalid name %q; use letters, numbers, '.', '-' or '_'", i, pkg.Name)
		}
		if strings.TrimSpace(pkg.Root) == "" {
			return fmt.Errorf("package %d (%s): root is required", i, pkg.Name)
		}
		if _, ok := seen[pkg.Name]; ok {
			return fmt.Errorf("package %d: duplicate package name %q", i, pkg.Name)
		}
		seen[pkg.Name] = struct{}{}
	}
	return nil
}
