package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	cli "github.com/pulseaiclub/pli"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/install"
	"github.com/pulseaiclub/phi/internal/project"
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

var pluginListCommand = cli.Command{
	Name: "list",
	Desc: "list discovered Lua plugins and their paths",
	Long: "Scans the configured plugin directories without running Lua code.",
}

var pluginInstallCommand = cli.Command{
	Name:    "install",
	ArgsUse: "<source>",
	Desc:    "install a Lua plugin into ~/.phi/plugins",
	Long: "Copies a local directory or Git source without running Lua code. " +
		"Use @<tag> or @<full-commit> to select a Git version. Restart Phi after installing.",
}

var pluginRemoveCommand = cli.Command{
	Name:    "remove",
	ArgsUse: "<id>",
	Desc:    "remove a managed Lua plugin from ~/.phi/plugins",
	Long:    "Removes only copies installed by 'phi plugin install'. Restart Phi after removing.",
}

func init() {
	pluginListCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&pluginListCommand, args); err != nil {
			return err
		}
		return listPlugins(os.Stdout)
	}
	pluginInitCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&pluginInitCommand, args); err != nil {
			return err
		}
		return initPlugin()
	}
	pluginInstallCommand.Run = func(args []string, _ cli.Flags) error {
		if len(args) != 1 {
			return pluginInstallCommand.Usagef("expected one plugin source")
		}
		root, err := project.PluginInstallRoot()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		record, err := install.Install(ctx, root, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Installed plugin %q at %q. Restart Phi to load it.\n", record.ID, record.Path)
		return nil
	}
	pluginRemoveCommand.Run = func(args []string, _ cli.Flags) error {
		if len(args) != 1 {
			return pluginRemoveCommand.Usagef("expected one plugin ID")
		}
		root, err := project.UserPluginRoot()
		if err != nil {
			return err
		}
		if err := install.Remove(root, args[0]); err != nil {
			return err
		}
		fmt.Printf("Removed plugin %q. Restart Phi to unload it.\n", args[0])
		return nil
	}
	pluginCommand.Add(&pluginInitCommand, &pluginListCommand, &pluginInstallCommand, &pluginRemoveCommand)
}

func listPlugins(w io.Writer) error {
	roots, err := project.DiscoverPluginRoots()
	if err != nil {
		return err
	}
	out := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	found := false
	for _, root := range roots {
		packages, err := discover.Discover(root)
		if err != nil {
			return err
		}
		for _, pkg := range packages {
			if !found {
				fmt.Fprintln(out, "NAME\tPATH\tSTATUS\tSOURCE\tCOMMIT")
				found = true
			}
			status, source, commit := "manual", "-", "-"
			record, err := install.Read(root, pkg.Name)
			switch {
			case err == nil:
				status, source = "managed", pluginListCell(record.Source)
				if record.Commit != "" {
					commit = pluginListCell(record.Commit)
				}
			case !errors.Is(err, os.ErrNotExist):
				status = "unknown"
			}
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n",
				pluginListCell(pkg.Name), pluginListCell(filepath.Join(root, pkg.Root)), status, source, commit)
		}
	}
	if !found {
		_, err := fmt.Fprintln(w, "(no plugins found)")
		return err
	}
	return out.Flush()
}

func pluginListCell(s string) string {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return strconv.Quote(s)
	}
	return s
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
