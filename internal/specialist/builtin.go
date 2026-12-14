package specialist

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed builtin/*.md
var builtinFS embed.FS

// Builtins parses the compiled-in specialist manifests, sorted by name.
func Builtins() ([]Manifest, error) {
	entries, err := fs.ReadDir(builtinFS, "builtin")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	out := make([]Manifest, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		data, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			return nil, err
		}
		m, err := Parse(e.Name(), data)
		if err != nil {
			return nil, fmt.Errorf("builtin specialist: %w", err)
		}
		out = append(out, m)
	}
	return out, nil
}

// mustBuiltins is Builtins for paths that cannot proceed without them: a
// broken embedded manifest is a build defect, not a runtime condition.
func mustBuiltins() []Manifest {
	ms, err := Builtins()
	if err != nil {
		panic(err)
	}
	return ms
}

// manifestFile is one *.md candidate in a specialist directory.
type manifestFile struct {
	path string
	data func() ([]byte, error)
}

// readManifestFiles lists the loadable manifests in dir, sorted by path so
// override precedence never depends on readdir order.
func readManifestFiles(dir string) ([]manifestFile, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []manifestFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		// Refuse symlinked manifests: a specialist file pointing outside its
		// scope would let one workspace load another's instructions silently.
		path := filepath.Join(dir, e.Name())
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		p := path
		out = append(out, manifestFile{path: p, data: func() ([]byte, error) { return os.ReadFile(p) }})
	}
	slices.SortFunc(out, func(a, b manifestFile) int { return strings.Compare(a.path, b.path) })
	return out, nil
}
