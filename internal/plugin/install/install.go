// Package install manages user-installed Lua plugin copies without loading Lua.
package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
)

// Record describes an installed copy.
type Record struct {
	ID   string
	Path string
}

func Install(ctx context.Context, root, source string) (Record, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Record{}, err
	}
	record := Record{}
	remote := strings.Contains(source, "://") || strings.HasPrefix(source, "github:")
	if !remote {
		if source, err = filepath.Abs(source); err != nil {
			return Record{}, err
		}
		if source, err = filepath.EvalSymlinks(source); err != nil {
			return Record{}, fmt.Errorf("resolve plugin source: %w", err)
		}
		if err := checkSource(source, root); err != nil {
			return Record{}, err
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Record{}, fmt.Errorf("create plugin directory: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Record{}, fmt.Errorf("resolve plugin directory: %w", err)
	}

	// The staged package is one level too deep for plugin discovery to see it.
	stage, err := os.MkdirTemp(root, ".phi-install-")
	if err != nil {
		return Record{}, fmt.Errorf("stage plugin: %w", err)
	}
	defer os.RemoveAll(stage)

	input := source
	if remote {
		input = filepath.Join(stage, "checkout")
		if _, err := checkout(ctx, source, input); err != nil {
			return Record{}, err
		}
	}
	staged := filepath.Join(stage, "package")
	record.ID, err = stagePlugin(ctx, input, staged)
	if err != nil {
		return Record{}, err
	}
	record.Path = filepath.Join(root, record.ID)

	if err := withPluginLock(root, record.ID, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return publish(staged, record)
	}); err != nil {
		return Record{}, fmt.Errorf("install plugin %q: %w", record.ID, err)
	}
	return record, nil
}

func publish(staged string, record Record) (err error) {
	entries, err := os.ReadDir(staged)
	if err != nil {
		return err
	}
	if err := os.Mkdir(record.Path, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("plugin directory %q already exists; it will not be overwritten", record.Path)
		}
		return err
	}
	// Reserve the destination without replacing even an empty directory. Move src
	// last so discovery sees nothing until the entire package is ready.
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(record.Path))
		}
	}()
	for _, entry := range entries {
		name := entry.Name()
		if name == "src" {
			continue
		}
		if err := os.Rename(filepath.Join(staged, name), filepath.Join(record.Path, name)); err != nil {
			return err
		}
	}

	return os.Rename(filepath.Join(staged, "src"), filepath.Join(record.Path, "src"))
}

func checkSource(source, root string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("plugin source %q must be a directory", source)
	}
	// A symlink or differently cased path can point inside the source tree.
	for dir := root; ; dir = filepath.Dir(dir) {
		ancestor, err := filepath.EvalSymlinks(dir)
		if err == nil {
			for ; ; ancestor = filepath.Dir(ancestor) {
				parent, err := os.Stat(ancestor)
				if err != nil {
					return err
				}
				if os.SameFile(info, parent) {
					return fmt.Errorf("plugin source %q contains the install directory", source)
				}
				if ancestor == filepath.Dir(ancestor) {
					return nil
				}
			}
		}
		if !errors.Is(err, os.ErrNotExist) || dir == filepath.Dir(dir) {
			return err
		}
	}
}

func stagePlugin(ctx context.Context, input, staged string) (string, error) {
	src, err := os.OpenRoot(input)
	if err != nil {
		return "", fmt.Errorf("open plugin source: %w", err)
	}
	defer src.Close()
	var id string
	if err := os.Mkdir(staged, 0o755); err != nil {
		return "", err
	}
	dst, err := os.OpenRoot(staged)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	if err := fs.WalkDir(src.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == "." {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(entry.Name(), ".git") || strings.EqualFold(path, ".phi-install.json") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return dst.Mkdir(name, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%q is not a regular file or directory", path)
		}
		parts := strings.Split(path, "/")
		if len(parts) == 3 && parts[0] == "src" && parts[2] == "init.lua" {
			if id != "" {
				return errors.New(
					"plugin source has multiple src/<id>/init.lua entries; use a single-plugin repository",
				)
			}
			id = parts[1]
			if err := validateID(id); err != nil {
				return err
			}
		}
		return copyFile(src, dst, name)
	}); err != nil {
		return "", fmt.Errorf("copy plugin: %w", err)
	}
	if id == "" {
		return "", errors.New("plugin source must contain src/<id>/init.lua")
	}
	return id, nil
}

func copyFile(src, dst *os.Root, name string) error {
	in, err := src.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", name)
	}
	out, err := dst.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644|info.Mode().Perm()&0o111)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func validateID(id string) error {
	if strings.EqualFold(id, "sdk") || strings.HasSuffix(id, ".") || !filepath.IsLocal(id) {
		return fmt.Errorf("invalid or reserved plugin ID %q", id)
	}
	return discover.Validate([]discover.Package{{Name: id, Root: id}})
}

func Remove(root, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	err := withPluginLock(root, id, func() error {
		original, err := os.Lstat(filepath.Join(root, id))
		if err != nil {
			return err
		}
		if !original.IsDir() {
			return fmt.Errorf("plugin %q is not a directory in %q", id, root)
		}
		if _, err := os.Stat(filepath.Join(root, id, "src", id, "init.lua")); err != nil {
			return fmt.Errorf("plugin %q has no entry file in %q: %w", id, root, err)
		}
		// Detach with one atomic rename so a crash never leaves a half-deleted
		// plugin, then delete outside the tree. No SameFile check on the detached
		// copy: os.SameFile reloads the pre-rename path, which no longer exists
		// on Windows.
		stage, err := os.MkdirTemp(root, ".phi-remove-")
		if err != nil {
			return err
		}
		detached := filepath.Join(stage, "package")
		if err := os.Rename(filepath.Join(root, id), detached); err != nil {
			_ = os.Remove(stage)
			return err
		}
		if err := os.RemoveAll(stage); err != nil {
			return fmt.Errorf("plugin detached; clean up %q: %w", stage, err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("remove plugin %q: %w", id, err)
	}
	return nil
}

func withPluginLock(root, id string, run func() error) error {
	// Serialize CLI mutations without putting an incomplete package into discovery.
	lock := filepath.Join(root, ".phi-lock-"+strings.ToLower(id))
	if err := os.Mkdir(lock, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf(
				"another operation holds %q; remove this empty lock directory only if no operation is running",
				lock,
			)
		}
		return err
	}
	return errors.Join(run(), os.Remove(lock))
}
