package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	cli "github.com/pulseaiclub/pli"
)

var pluginCommand = cli.Command{
	Name: "plugin",
	Desc: "manage Lua plugins",
}

var pluginInitCommand = cli.Command{
	Name: "init",
	Desc: "create a Lua plugin template in the current directory",
	Long: "Uses the current directory name as the plugin ID and creates src/<id>/init.lua. " +
		"An existing entry is never overwritten.",
}

func init() {
	pluginInitCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&pluginInitCommand, args); err != nil {
			return err
		}
		return initPlugin()
	}
	pluginCommand.Add(&pluginInitCommand)
}

// Keep the ID usable as a prefix for tool names across model providers.
var pluginInitName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func initPlugin() error {
	projectDir, err := os.OpenRoot(".")
	if err != nil {
		return fmt.Errorf("open current directory: %w", err)
	}
	defer projectDir.Close()

	name, err := pluginDirectoryName(projectDir)
	if err != nil {
		return fmt.Errorf("determine plugin directory name: %w", err)
	}
	if !pluginInitName.MatchString(name) {
		return fmt.Errorf(
			"invalid plugin directory name %q; start with an ASCII letter or digit and use only ASCII letters, digits, '-' or '_'",
			name,
		)
	}

	src := filepath.Join("src", name)
	if err := projectDir.MkdirAll(src, 0o755); err != nil {
		return fmt.Errorf("create plugin source directory: %w", err)
	}
	entry := filepath.Join(src, "init.lua")
	f, err := projectDir.OpenFile(entry, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("plugin entry %s already exists; edit it instead", entry)
	}
	if err != nil {
		return fmt.Errorf("create plugin entry %s: %w", entry, err)
	}
	_, writeErr := fmt.Fprintf(f, pluginTemplate, name, name+"_echo")
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return fmt.Errorf("write plugin entry %s: %w; remove the incomplete file before retrying", entry, err)
	}
	fmt.Printf("Created %s for plugin %q.\n", entry, name)
	return nil
}

func pluginDirectoryName(dir *os.Root) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}
	current, err := dir.Stat(".")
	if err != nil {
		return "", err
	}
	name := filepath.Base(cwd)
	parent := filepath.Dir(cwd)
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrPermission) {
		// An accessible current directory need not have a listable parent.
		info, statErr := os.Stat(cwd)
		if statErr == nil && os.SameFile(current, info) {
			return name, nil
		}
	}
	if err != nil {
		return "", err
	}
	// Discovery uses the directory entry's spelling, which can differ from $PWD.
	for _, entry := range entries {
		if !entry.IsDir() || !strings.EqualFold(entry.Name(), name) {
			continue
		}
		info, err := os.Stat(filepath.Join(parent, entry.Name()))
		if err == nil && os.SameFile(current, info) {
			return entry.Name(), nil
		}
	}
	return "", fmt.Errorf("cannot identify the current directory in %s", parent)
}

const pluginTemplate = `local M = { id = %q, api = 1, version = "0.1.0" }

function M.setup(phi)
  phi.tool {
    name = %q,
    description = "Echo the input text",
    readable = true,
    input = { text = phi.schema.string("Text to echo") },
    run = function(input)
      return input.text
    end,
  }
end

return M
`
