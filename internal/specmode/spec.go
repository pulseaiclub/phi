package specmode

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const SpecDirName = ".phi/specs"

type SaveOptions struct {
	WorkspaceRoot string
	Title         string
	Plan          string
	Now           func() time.Time
}

type SavedSpec struct {
	ID           string
	Title        string
	Path         string
	RelativePath string
}

var slugSeparator = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(title string) string {
	slug := strings.Trim(slugSeparator.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if slug == "" {
		return "spec"
	}
	return strings.TrimSuffix(slug[:min(len(slug), 60)], "-")
}

// Anchor file operations to the spec directory, and reject redirected directories
// even when a symlink would stay inside the workspace.
func openSpecDir(workspaceRoot string, create bool) (*os.Root, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil, errors.New("workspace root is required")
	}
	abs, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("open workspace root: %w", err)
	}
	defer root.Close()

	dir := filepath.FromSlash(SpecDirName)
	for _, name := range []string{filepath.Dir(dir), dir} {
		if create {
			if err := root.Mkdir(name, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, fmt.Errorf("create spec directory: %w", err)
			}
		}
		info, err := root.Lstat(name)
		if err != nil {
			return nil, fmt.Errorf("stat spec directory: %w", err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("expected a directory, not a file or symlink: %s", name)
		}
	}
	return root.OpenRoot(dir)
}

func SaveDraft(options SaveOptions) (SavedSpec, error) {
	title := strings.TrimSpace(options.Title)
	if title == "" {
		return SavedSpec{}, errors.New("title is required")
	}
	plan := strings.TrimSpace(options.Plan)
	if plan == "" {
		return SavedSpec{}, errors.New("plan is required")
	}
	dir, err := openSpecDir(options.WorkspaceRoot, true)
	if err != nil {
		return SavedSpec{}, err
	}
	defer dir.Close()
	now := options.Now
	if now == nil {
		now = time.Now
	}
	base := now().UTC().Format(time.DateOnly) + "-" + slugify(title)
	for n := 1; n <= 1000; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		name := id + ".md"
		file, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return SavedSpec{}, fmt.Errorf("create spec file: %w", err)
		}
		_, writeErr := file.WriteString(plan + "\n")
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = dir.Remove(name)
			return SavedSpec{}, fmt.Errorf("write spec file: %w", err)
		}
		return SavedSpec{
			ID:           id,
			Title:        title,
			Path:         filepath.Join(dir.Name(), name),
			RelativePath: SpecDirName + "/" + name,
		}, nil
	}
	return SavedSpec{}, fmt.Errorf("too many spec file name collisions for %q", base)
}

// LoadSpecFile accepts an absolute or workspace-relative path and returns the
// reviewed Markdown and its absolute path.
func LoadSpecFile(workspaceRoot, specFilePath string) (string, string, error) {
	path := strings.TrimSpace(specFilePath)
	if path == "" {
		return "", "", errors.New("spec file path is required")
	}
	dir, err := openSpecDir(workspaceRoot, false)
	if err != nil {
		return "", "", err
	}
	defer dir.Close()
	base := filepath.FromSlash(SpecDirName)
	if filepath.IsAbs(path) {
		base = dir.Name()
	}
	name, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(name) || name == "." {
		return "", "", fmt.Errorf("spec file must be inside %s: %s", SpecDirName, path)
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return "", "", fmt.Errorf("stat spec file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("spec file is not a regular file: %s", path)
	}
	data, err := dir.ReadFile(name)
	if err != nil {
		return "", "", fmt.Errorf("read spec file: %w", err)
	}
	body := strings.TrimRight(string(data), "\n")
	if strings.TrimSpace(body) == "" {
		return "", "", fmt.Errorf("spec file is empty: %s", path)
	}
	return body, filepath.Join(dir.Name(), name), nil
}
